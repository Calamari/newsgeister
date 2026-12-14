package feature_test

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/agent"
	"app/database/factories"
	"app/internal/rank"
	"app/internal/rules"
	"app/internal/text"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

type agentProposal struct {
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Effect      string `json:"effect"`
	Confirm     string `json:"confirm"`
	Applied     bool   `json:"applied"`
}

type agentMessage struct {
	ID        int64           `json:"id"`
	Role      string          `json:"role"`
	Body      string          `json:"body"`
	Proposals []agentProposal `json:"proposals"`
}

type agentConversation struct {
	ID       int64          `json:"id"`
	State    string         `json:"state"`
	Messages []agentMessage `json:"messages"`
}

// latestConversation is the person's latest conversation as the Agent page
// shows it.
func latestConversation(t *testing.T, client, reader *laraveltest.Client, userID int64) agentConversation {
	t.Helper()
	var id int64
	err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select id from agent_conversations where user_id = $1 order by id desc limit 1`, userID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return reader.Get(fmt.Sprintf("/agent?conversation=%d", id)).AssertOK().AssertInertia("Agent/Index").
		Prop[agentConversation]("conversation")
}

// quickAnswer sends a quick answer about the item and returns the answer.
func quickAnswer(t *testing.T, client, reader *laraveltest.Client, userID, itemID int64, key string) agentMessage {
	t.Helper()
	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"item": itemID, "quick": key}).AssertRedirectContains("/agent?conversation=")
	c := latestConversation(t, client, reader, userID)
	last := c.Messages[len(c.Messages)-1]
	if last.Role != "quick" {
		t.Fatalf("last message %+v, want a quick answer", last)
	}

	return last
}

var effectNumbers = regexp.MustCompile(`Would have (hidden|turned down|turned up|shown) (\d+) (more next to|of) the (\d+) stor`)

func effectOf(t *testing.T, p agentProposal) (verb string, n, of int) {
	t.Helper()
	m := effectNumbers.FindStringSubmatch(p.Effect)
	if m == nil {
		t.Fatalf("effect %q has no numbers", p.Effect)
	}
	n, _ = strconv.Atoi(m[2])
	of, _ = strconv.Atoi(m[4])

	return m[1], n, of
}

func proposalTitled(t *testing.T, m agentMessage, title string) int {
	t.Helper()
	i := slices.IndexFunc(m.Proposals, func(p agentProposal) bool { return p.Title == title })
	if i < 0 {
		t.Fatalf("no proposal %q among %+v", title, m.Proposals)
	}

	return i
}

func TestAQuickAnswerRuleChangesTheStreamExactlyAsSimulated(t *testing.T) {
	t.Run("each simulation reads the stories", func(t *testing.T) { quickAnswerAsSimulated(t, 0) })
	// The agent page warms a simulator that the quick answers share until
	// a rule changes.
	t.Run("shared simulations", func(t *testing.T) { quickAnswerAsSimulated(t, time.Minute) })
}

func quickAnswerAsSimulated(t *testing.T, share time.Duration) {
	client := tests.New(t)
	services.From(client.Context()).Stream.SimulationTTL = share
	user := client.Create(factories.User)
	bote, loop := streamSource(t, client, "Stadtbote"), streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, bote, "filter")
	follow(t, client, user.ID, loop, "filter")
	var target int64
	for i, hype := range []int{20, 45, 72, 78, 91, 30} {
		id := addStory(t, client, fixtureStory{Source: loop, Title: fmt.Sprintf("Loop %d", hype), Facts: 70, Hype: hype, AI: 5, Age: (time.Duration(i) + 1) * time.Hour})
		if hype == 78 {
			target = id
		}
	}
	for i, hype := range []int{15, 85, 40} {
		addStory(t, client, fixtureStory{Source: bote, Title: fmt.Sprintf("Bote %d", hype), Facts: 70, Hype: hype, AI: 5, Age: (time.Duration(i) + 1) * 90 * time.Minute})
	}
	// Under the person's facts limit: the stream doesn't show it, nor does
	// the simulation count it as hidden.
	addStory(t, client, fixtureStory{Source: loop, Title: "Loop thin", Facts: 5, Hype: 95, AI: 5})
	reader := client.ActingAs(&user)
	before := reader.Get("/stream").AssertOK().Prop[int]("total")
	reader.Get(fmt.Sprintf("/agent?item=%d", target)).AssertOK()

	answer := quickAnswer(t, client, reader, user.ID, target, "hype")
	hide := proposalTitled(t, answer, "Hide hype above 70 from LifeLoop")
	verb, hidden, ranked := effectOf(t, answer.Proposals[hide])
	if verb != "hidden" || hidden != 3 || ranked != before {
		t.Fatalf("effect %q", answer.Proposals[hide].Effect)
	}
	if d := answer.Proposals[hide].Description; d != "Hide stories with hype above 70, from LifeLoop." {
		t.Errorf("description %q", d)
	}
	client.AssertDatabaseCount("rules", 0)

	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": hide}).AssertRedirectBack()
	client.AssertDatabaseHas("rules", db.Values{"user_id": user.ID, "name": "Hide hype above 70 from LifeLoop", "enabled": true})
	after := streamOf(t, reader, "/stream")
	if total := reader.Get("/stream").AssertOK().Prop[int]("total"); before-total != hidden {
		t.Fatalf("the stream lost %d stories, the simulation said %d", before-total, hidden)
	}
	for _, s := range after {
		if s.Source == "LifeLoop" && s.Signals.Hype != nil && *s.Signals.Hype > 70 {
			t.Errorf("%q is still shown", s.Title)
		}
	}

	// The second proposal turns down the rest: the simulation's count is
	// what the stream then ranks lower, with the rule named in "Why?".
	answer = quickAnswer(t, client, reader, user.ID, target, "hype")
	down := proposalTitled(t, answer, "Turn down hype above 70")
	verb, lowered, _ := effectOf(t, answer.Proposals[down])
	if verb != "turned down" || lowered != 1 {
		t.Fatalf("effect %q", answer.Proposals[down].Effect)
	}
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": down}).AssertRedirectBack()
	stories := streamOf(t, reader, "/stream")
	named := 0
	for _, s := range stories {
		if strings.Contains(s.Why, "Your rule “Turn down hype above 70” ranked this lower.") {
			named++
			if s.Title != "Bote 85" {
				t.Errorf("%q was turned down", s.Title)
			}
		}
	}
	if named != lowered || stories[len(stories)-1].Title != "Bote 85" {
		t.Errorf("turned down %d, last %q", named, stories[len(stories)-1].Title)
	}

	// Applying again changes nothing.
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": down}).AssertRedirectBack()
	client.AssertDatabaseCount("rules", 2)
}

func TestEveryQuickAnswerProposesSomething(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Ten habits", Facts: 30, Hype: 74, AI: 91, Labels: []string{"listicle"}})
	addStory(t, client, fixtureStory{Source: loop, Title: "Another", Facts: 60, Hype: 20, AI: 10, Age: 2 * time.Hour})
	reader := client.ActingAs(&user)

	machine := quickAnswer(t, client, reader, user.ID, story, "machine")
	if !strings.Contains(machine.Body, "AI likelihood 91") || !strings.Contains(machine.Proposals[0].Description, "AI counts only where a language model") {
		t.Errorf("machine-written: %+v", machine)
	}
	topic := quickAnswer(t, client, reader, user.ID, story, "topic")
	proposalTitled(t, topic, "Turn down listicle")
	proposalTitled(t, topic, "Just this one")

	source := quickAnswer(t, client, reader, user.ID, story, "source")
	for _, title := range []string{"Only strong matches from LifeLoop", "Turn down LifeLoop", "Unsubscribe from LifeLoop"} {
		i := proposalTitled(t, source, title)
		if source.Proposals[i].Effect != "LifeLoop sent 2 stories last week. You read 0." {
			t.Errorf("%s: effect %q", title, source.Proposals[i].Effect)
		}
	}
	unsubscribe := proposalTitled(t, source, "Unsubscribe from LifeLoop")
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": source.ID, "proposal": unsubscribe}).AssertInvalid("proposal")
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "source_id": loop})
	strong := proposalTitled(t, source, "Only strong matches from LifeLoop")
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": source.ID, "proposal": strong}).AssertRedirectBack()
	client.AssertDatabaseHas("subscriptions", db.Values{"user_id": user.ID, "source_id": loop, "mode": "strong_only"})

	hype := quickAnswer(t, client, reader, user.ID, story, "hype")
	just := proposalTitled(t, hype, "Just this one")
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": hype.ID, "proposal": just}).AssertRedirectBack()
	client.AssertDatabaseHas("votes", db.Values{"user_id": user.ID, "item_id": story, "value": -1})
	client.AssertDatabaseCount("rules", 0)
}

func TestTheScoreSeemsWrongFlagsTheStoryForTheEvalWithANote(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	admin := client.Create(factories.User, func(u *models.User) { u.IsAdmin = true })
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Badly scored", Facts: 30, Hype: 74, AI: 91})
	reader := client.ActingAs(&user)

	answer := quickAnswer(t, client, reader, user.ID, story, "score")
	if len(answer.Proposals) != 0 || !strings.HasPrefix(answer.Body, "Thanks.") {
		t.Errorf("answer %+v", answer)
	}
	client.AssertDatabaseHas("eval_flags", db.Values{"item_id": story, "user_id": user.ID})
	conversation := latestConversation(t, client, reader, user.ID)
	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"conversation": conversation.ID, "text": "It has many sources, facts should be high."}).
		AssertRedirectContains("/agent?conversation=")
	client.AssertDatabaseHas("eval_flags", db.Values{"item_id": story, "note": "It has many sources, facts should be high."})
	client.AssertDatabaseCount("rules", 0)

	candidates := client.ActingAs(&admin).Get("/admin/eval?list=user_flag").AssertOK().Prop[[]struct {
		ItemID int64  `json:"itemId"`
		Detail string `json:"detail"`
	}]("candidates")
	if len(candidates) != 1 || candidates[0].ItemID != story || candidates[0].Detail != "flagged by 1 reader: It has many sources, facts should be high." {
		t.Errorf("candidates %+v", candidates)
	}
}

func TestWithoutAKeyWrittenMessagesGetANoticeNotAReply(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)
	reader.Get("/agent").AssertOK().AssertInertia("Agent/Index").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Equals("llm", false).Etc()
	})

	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"text": "Less crypto please"}).AssertRedirectContains("/agent?conversation=")
	c := latestConversation(t, client, reader, user.ID)
	if len(c.Messages) != 2 || c.Messages[1].Role != "notice" || c.Messages[1].Proposals == nil {
		t.Fatalf("messages %+v", c.Messages)
	}
	client.AssertDatabaseCount("ai_calls", 0)
}

func TestConversationsRulesAndProposalsArePrivate(t *testing.T) {
	client := tests.New(t)
	owner, other := client.Create(factories.User), client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, owner.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Hype", Facts: 70, Hype: 80, AI: 5})
	reader := client.ActingAs(&owner)
	answer := quickAnswer(t, client, reader, owner.ID, story, "hype")
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": 0}).AssertRedirectBack()
	conversation := latestConversation(t, client, reader, owner.ID)
	var ruleID int64
	if err := db.From(client.Context()).QueryRowContext(client.Context(), `select id from rules`).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}

	intruder := client.ActingAs(&other)
	intruder.Get(fmt.Sprintf("/agent?conversation=%d", conversation.ID)).AssertNotFound()
	intruder.Get(fmt.Sprintf("/agent?item=%d", story)).AssertNotFound()
	intruder.From("/agent").PostJSON("/agent/messages", map[string]any{"conversation": conversation.ID, "text": "hi"}).AssertNotFound()
	intruder.From("/agent").PostJSON("/agent/messages", map[string]any{"item": story, "quick": "hype"}).AssertNotFound()
	intruder.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": 1}).AssertNotFound()
	intruder.From("/agent").PatchJSON(fmt.Sprintf("/rules/%d", ruleID), map[string]any{"enabled": false}).AssertNotFound()
	intruder.From("/agent").DeleteJSON(fmt.Sprintf("/rules/%d", ruleID)).AssertNotFound()
	intruder.Get("/rules").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("rules", 0).Etc()
	})
	client.AssertDatabaseHas("rules", db.Values{"id": ruleID, "enabled": true})
	client.AssertDatabaseCount("agent_messages", 2)
}

func TestYourRulesRenameSwitchOffAndDelete(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Hype", Facts: 70, Hype: 80, AI: 5})
	addStory(t, client, fixtureStory{Source: loop, Title: "Calm", Facts: 70, Hype: 10, AI: 5, Age: 2 * time.Hour})
	reader := client.ActingAs(&user)
	answer := quickAnswer(t, client, reader, user.ID, story, "hype")
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": 0}).AssertRedirectBack()
	var ruleID int64
	if err := db.From(client.Context()).QueryRowContext(client.Context(), `select id from rules`).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	if got := len(streamOf(t, reader, "/stream")); got != 1 {
		t.Fatalf("%d stories with the rule on", got)
	}

	// The counts look at the stories since the rule was made.
	exec(t, client.Context(), `update rules set created_at = now() - interval '1 day'`)
	page := reader.Get("/rules").AssertOK().AssertInertia("Rules/Index").AssertDeferred("ruleCounts").LoadDeferredProps()
	counts := page.Prop[map[string]struct {
		Hidden int    `json:"hidden"`
		Text   string `json:"text"`
	}]("ruleCounts")
	if c := counts[strconv.FormatInt(ruleID, 10)]; c.Hidden != 1 || c.Text != "would hide 1 story since" {
		t.Errorf("counts %+v", counts)
	}
	// The cached counts read in each person's language.
	german := client.ActingAs(&user).WithHeader("Accept-Language", "de").Get("/rules").AssertOK().LoadDeferredProps().Prop[map[string]struct {
		Text string `json:"text"`
	}]("ruleCounts")
	if c := german[strconv.FormatInt(ruleID, 10)]; c.Text != "würde seit Erstellung 1 Artikel ausblenden" {
		t.Errorf("German counts %+v", german)
	}

	reader.From("/agent").PatchJSON(fmt.Sprintf("/rules/%d", ruleID), map[string]any{"name": "  No hype from LifeLoop "}).AssertRedirectBack()
	reader.From("/agent").PatchJSON(fmt.Sprintf("/rules/%d", ruleID), map[string]any{"enabled": false}).AssertRedirectBack()
	client.AssertDatabaseHas("rules", db.Values{"id": ruleID, "name": "No hype from LifeLoop", "enabled": false})
	if got := len(streamOf(t, reader, "/stream")); got != 2 {
		t.Fatalf("%d stories with the rule off", got)
	}
	reader.From("/agent").DeleteJSON(fmt.Sprintf("/rules/%d", ruleID)).AssertRedirectBack()
	client.AssertDatabaseCount("rules", 0)
}

func TestConversationsAreDeletedAfterThirtyDays(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	client.ActingAs(&user).From("/agent").PostJSON("/agent/messages", map[string]any{"text": "Old"}).AssertRedirectContains("/agent?conversation=")
	exec(t, client.Context(), `update agent_conversations set updated_at = now() - interval '31 days'`)
	client.ActingAs(&user).From("/agent").PostJSON("/agent/messages", map[string]any{"text": "New"}).AssertRedirectContains("/agent?conversation=")

	if err := (jobs.PruneConversations{}).Handle(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("agent_conversations", 1)
	client.AssertDatabaseCount("agent_messages", 2)
}

func TestAProposalAppliedTwiceAtOnceMakesOneRule(t *testing.T) {
	client := tests.NewCommitting(t)
	if _, err := db.Exec(client.Context(), "truncate users restart identity cascade"); err != nil {
		t.Fatal(err)
	}
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Hyped", Facts: 70, Hype: 85, AI: 5})
	reader := client.ActingAs(&user)
	answer := quickAnswer(t, client, reader, user.ID, story, "hype")
	hide := proposalTitled(t, answer, "Hide hype above 80 from LifeLoop")

	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": hide}).AssertRedirectBack()
		})
	}
	wg.Wait()
	var n int
	_ = db.From(client.Context()).QueryRowContext(client.Context(), `select count(*) from rules where user_id = $1`, user.ID).Scan(&n)
	if n != 1 {
		t.Errorf("%d rules from one proposal", n)
	}

	// The same rule from a new answer is refused too.
	again := quickAnswer(t, client, reader, user.ID, story, "hype")
	if p := again.Proposals[proposalTitled(t, again, "Hide hype above 80 from LifeLoop")]; p.Applied {
		t.Fatal("the new proposal is applied already")
	}
	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": again.ID, "proposal": hide}).
		AssertInvalid("proposal")
}

// Quick answers, their proposals and Your rules speak the person's
// language; the rule a proposal makes keeps the name it was given.
func TestQuickAnswersAndRulesInGerman(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Zehn Tipps", Facts: 30, Hype: 74, AI: 91})
	addStory(t, client, fixtureStory{Source: loop, Title: "Noch einer", Facts: 60, Hype: 20, AI: 10, Age: 2 * time.Hour})
	reader := client.ActingAs(&user).WithHeader("Accept-Language", "de")

	hype := quickAnswer(t, client, reader, user.ID, story, "hype")
	if hype.Body != "Dieser Artikel hat Hype 74. Diese Regeln würden ihn und ähnliche Artikel erfassen." {
		t.Errorf("body %q", hype.Body)
	}
	i := proposalTitled(t, hype, "Hype über 70 von LifeLoop ausblenden")
	if p := hype.Proposals[i]; p.Description != "Artikel mit Hype über 70 aus LifeLoop ausblenden." ||
		!strings.HasPrefix(p.Effect, "Hätte ") {
		t.Errorf("proposal %+v", p)
	}
	proposalTitled(t, hype, "Nur dieser")

	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": hype.ID, "proposal": i}).AssertRedirectBack()
	client.AssertDatabaseHas("rules", db.Values{"user_id": user.ID, "name": "Hype über 70 von LifeLoop ausblenden"})
	rows := reader.Get("/agent").AssertOK().Prop[[]struct {
		Explanation string `json:"explanation"`
	}]("rules")
	if len(rows) != 1 || rows[0].Explanation != "Artikel mit Hype über 70 aus LifeLoop ausblenden." {
		t.Errorf("rules %+v", rows)
	}
	english := client.ActingAs(&user).WithHeader("Accept-Language", "en").Get("/agent").AssertOK().Prop[[]struct {
		Explanation string `json:"explanation"`
	}]("rules")
	if english[0].Explanation != "Hide stories with hype above 70, from LifeLoop." {
		t.Errorf("English rules %+v", english)
	}

	score := quickAnswer(t, client, reader, user.ID, story, "score")
	if !strings.HasPrefix(score.Body, "Danke.") {
		t.Errorf("score answer %q", score.Body)
	}
	conversation := latestConversation(t, client, reader, user.ID)
	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"conversation": conversation.ID, "text": "Zu viele Quellen fehlen."}).
		AssertRedirectContains("/agent?conversation=")
	client.AssertDatabaseHas("eval_flags", db.Values{"item_id": story, "note": "Zu viele Quellen fehlen."})
}

func TestEffectLinesAgreeWithOneStory(t *testing.T) {
	hide := rules.Rule{Action: rules.Action{Type: rules.Hide}}
	show := rules.Rule{Action: rules.Action{Type: rules.AlwaysShow}}
	de := text.In("de")
	for _, tc := range []struct{ got, want string }{
		{agent.EffectLine(de, hide, rank.Effect{Ranked: 1}, nil, ""), "Hätte 0 von 1 Artikel ausgeblendet, den dein Stream in den letzten 7 Tagen gezeigt hat."},
		{agent.EffectLine(de, hide, rank.Effect{Ranked: 3, Hidden: 2}, nil, ""), "Hätte 2 der 3 Artikel ausgeblendet, die dein Stream in den letzten 7 Tagen gezeigt hat."},
		{agent.EffectLine(de, show, rank.Effect{Ranked: 1, Shown: 2}, nil, ""), "Hätte 2 weitere neben dem 1 Artikel gezeigt, den dein Stream in den letzten 7 Tagen gezeigt hat."},
		{agent.EffectLine(text.In("en"), hide, rank.Effect{Ranked: 1}, nil, ""), "Would have hidden 0 of the 1 story your stream showed in the last 7 days."},
	} {
		if tc.got != tc.want {
			t.Errorf("got  %q\nwant %q", tc.got, tc.want)
		}
	}
}
