package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/internal/ai"
	llm "app/internal/ai/agent"
	"app/internal/store"
	"app/jobs"
	"app/legal"
	"app/models"
	"app/services"
	"app/stream"
)

// Jobs are the agent's queued jobs, for the app's job list.
var Jobs = []any{Reply{}}

// ErrBusy is returned for a message sent while the agent still works on
// the last one.
var ErrBusy = errors.New("the agent is still answering")

// LimitError is returned when the person has sent the agent all the
// messages of the day.
type LimitError struct{ Limit int }

func (e LimitError) Error() string {
	return fmt.Sprintf("You've sent the agent %d messages today, the most there can be. The quick answers still work.", e.Limit)
}

// The notices, as message ids (internal/text): for a written message
// without a language model, and for a reply that didn't come.
const (
	noticeNoAgent = "agent.notice.noAgent"
	noticeFailed  = "agent.notice.failed"
	noticeRefused = "agent.notice.refused"
	noticeTooLong = "agent.notice.tooLong"
	// noticeUnavailable: the provider doesn't know the configured model;
	// /admin warns about it (admin.State.UnavailableModels).
	noticeUnavailable = "agent.notice.unavailable"
)

// replyTimeout bounds the Reply job; a turn gets less (turnTimeout), so
// that it can still write its notice. A conversation pending for longer
// than replyTimeout lost its job and counts as failed.
const (
	replyTimeout = 5 * time.Minute
	turnTimeout  = 4 * time.Minute
)

// Message is what the person sends: free text, or the key of a quick
// answer about the conversation's story.
type Message struct {
	Text  string
	Quick string
}

// Send adds the person's message to their conversation (a new one about
// itemID when conversationID is 0) and answers it: quick answers right
// away, written messages through the language model agent in a queued job.
func Send(ctx context.Context, user *models.User, conversationID int64, itemID *int64, m Message) (int64, error) {
	var id int64
	dispatch := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		var err error
		id, dispatch, err = send(ctx, user, conversationID, itemID, m)
		return err
	})
	if err != nil || !dispatch {
		return id, err
	}
	if _, err := queue.Dispatch(ctx, Reply{ConversationID: id, Language: legal.Lang(ctx)}); err != nil {
		// Without its job the reply never comes: say so instead of waiting.
		fail(context.WithoutCancel(ctx), id, noticeFailed)
		return id, err
	}

	return id, nil
}

// send stores the person's message and reports whether the language model
// agent should answer it.
func send(ctx context.Context, user *models.User, conversationID int64, itemID *int64, m Message) (int64, bool, error) {
	svc := services.From(ctx)
	// The person's messages take turns, so that the daily cap holds and
	// one reply runs at a time.
	if err := svc.Store.Lock(ctx, "agent", user.ID); err != nil {
		return 0, false, err
	}
	conversation, story, err := open(ctx, user, conversationID, itemID)
	if err != nil {
		return 0, false, err
	}
	id := conversation.ID
	if conversation.State == store.ConversationPending {
		if date.Now(ctx).Sub(conversation.UpdatedAt) < replyTimeout {
			return id, false, ErrBusy
		}
		// The reply's job is gone (a worker stopped mid-turn).
		if _, err := svc.Store.AddMessage(ctx, id, store.RoleNotice, lang(ctx).T(noticeFailed, nil), nil); err != nil {
			return id, false, err
		}
		if err := svc.Store.SetConversationState(ctx, id, store.ConversationFailed); err != nil {
			return id, false, err
		}
	}

	if m.Quick != "" {
		label := QuickAnswerLabel(ctx, m.Quick)
		if label == "" || story == nil {
			return id, false, ErrNotFound
		}
		body, proposals, err := Quick(ctx, user, *story, m.Quick)
		if err != nil {
			return id, false, err
		}
		if _, err := svc.Store.AddMessage(ctx, id, store.RoleChoice, label, nil); err != nil {
			return id, false, err
		}
		_, err = svc.Store.AddMessage(ctx, id, store.RoleQuick, body, proposals)

		return id, false, err
	}

	text := strings.TrimSpace(m.Text)
	messages, err := svc.Store.Messages(ctx, id)
	if err != nil {
		return id, false, err
	}
	if n := len(messages); n > 0 && messages[n-1].Role == store.RoleQuick && isFlagThanks(messages[n-1].Body) && story != nil {
		if _, err := svc.Store.AddEvalFlagNote(ctx, user.ID, story.ID, text); err != nil {
			return id, false, err
		}
		if _, err := svc.Store.AddMessage(ctx, id, store.RolePerson, text, nil); err != nil {
			return id, false, err
		}
		_, err := svc.Store.AddMessage(ctx, id, store.RoleQuick, lang(ctx).T("agent.flagNoted", nil), nil)

		return id, false, err
	}

	if svc.AI.Agent() == nil {
		if _, err := svc.Store.AddMessage(ctx, id, store.RolePerson, text, nil); err != nil {
			return id, false, err
		}
		_, err := svc.Store.AddMessage(ctx, id, store.RoleNotice, lang(ctx).T(noticeNoAgent, nil), nil)
		return id, false, err
	}
	day := date.Now(ctx).UTC().Truncate(24 * time.Hour)
	sent, err := svc.Store.ModelMessagesSince(ctx, user.ID, day)
	if err != nil {
		return id, false, err
	}
	if limit := user.Entitlements(ctx).AgentMessagesPerDay; sent >= limit {
		return id, false, LimitError{Limit: limit}
	}
	if _, err := svc.Store.AddModelMessage(ctx, id, text); err != nil {
		return id, false, err
	}
	err = svc.Store.SetConversationState(ctx, id, store.ConversationPending)

	return id, err == nil, err
}

// fail ends a pending reply with a notice (a message id). It is used where
// the request or job may be out of time, so the caller passes a context
// that isn't.
func fail(ctx context.Context, conversationID int64, notice string) {
	svc := services.From(ctx)
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := svc.Store.AddMessage(ctx, conversationID, store.RoleNotice, lang(ctx).T(notice, nil), nil); err != nil {
			return err
		}
		return svc.Store.SetConversationState(ctx, conversationID, store.ConversationFailed)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Ending the agent's reply failed.", "conversation", conversationID, "error", err)
	}
}

// open returns the person's conversation and its story, starting a new
// conversation when conversationID is 0.
func open(ctx context.Context, user *models.User, conversationID int64, itemID *int64) (store.Conversation, *Story, error) {
	svc := services.From(ctx)
	var conversation store.Conversation
	if conversationID > 0 {
		c, found, err := svc.Store.Conversation(ctx, user.ID, conversationID)
		if err != nil {
			return c, nil, err
		}
		if !found {
			return c, nil, ErrNotFound
		}
		conversation = c
		itemID = c.ItemID
	}
	var story *Story
	if itemID != nil {
		s, err := LoadStory(ctx, user, *itemID)
		if errors.Is(err, ErrNoStory) && conversationID == 0 {
			return conversation, nil, ErrNotFound
		}
		if err != nil && !errors.Is(err, ErrNoStory) {
			return conversation, nil, err
		}
		if err == nil {
			story = &s
		}
	}
	if conversationID == 0 {
		id, err := svc.Store.CreateConversation(ctx, user.ID, itemID)
		if err != nil {
			return conversation, nil, err
		}
		conversation = store.Conversation{ID: id, UserID: user.ID, ItemID: itemID, State: store.ConversationIdle}
	}

	return conversation, story, nil
}

// Reply has the language model agent answer the conversation's last
// message. A reply that can't come becomes a notice; the job doesn't retry,
// since the person is waiting and can send again. Should the job itself
// fail (the database, the worker's timeout), Failed writes the notice.
type Reply struct {
	ConversationID int64 `json:"conversation_id"`
	// Language is the language the message was sent in, for the
	// proposals' sentences.
	Language string `json:"language,omitempty"`
}

func (Reply) JobName() string { return "agent.reply" }

func (Reply) JobOptions() queue.Options {
	return queue.Options{Queue: jobs.QueueAgent, MaxErrors: 1, Timeout: replyTimeout}
}

func (j Reply) Handle(ctx context.Context) error {
	ctx = legal.WithLang(ctx, j.Language)
	svc := services.From(ctx)
	conversation, found, err := svc.Store.ConversationByID(ctx, j.ConversationID)
	if err != nil || !found || conversation.State != store.ConversationPending {
		return err
	}
	user, err := model.Find[models.User](ctx, conversation.UserID)
	if err != nil {
		return err
	}

	turn, cancel := context.WithTimeout(ctx, turnTimeout)
	reply, err := answer(turn, &user, conversation)
	cancel()
	// The turn may have used up its time: what follows must still happen.
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		slog.WarnContext(ctx, "The agent gave no reply.", "conversation", conversation.ID, "error", err)
		notice := noticeFailed
		switch {
		case errors.Is(err, ai.ErrRefused):
			notice = noticeRefused
		case errors.Is(err, ai.ErrMaxTokens):
			notice = noticeTooLong
		case errors.Is(err, ai.ErrModelUnavailable):
			notice = noticeUnavailable
		}
		fail(ctx, conversation.ID, notice)
		return nil
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := svc.Store.AddMessage(ctx, conversation.ID, store.RoleAgent, reply.Text, reply.Proposals); err != nil {
			return err
		}
		return svc.Store.SetConversationState(ctx, conversation.ID, store.ConversationIdle)
	})
}

// Failed ends the reply with a notice when the job failed for good, so the
// conversation doesn't stay pending.
func (j Reply) Failed(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "The agent's reply job failed.", "conversation", j.ConversationID, "error", err)
	svc := services.From(ctx)
	ctx = legal.WithLang(context.WithoutCancel(ctx), j.Language)
	conversation, found, lookupErr := svc.Store.ConversationByID(ctx, j.ConversationID)
	if lookupErr != nil || !found || conversation.State != store.ConversationPending {
		return lookupErr
	}
	fail(ctx, j.ConversationID, noticeFailed)

	return nil
}

func answer(ctx context.Context, user *models.User, conversation store.Conversation) (llm.Reply, error) {
	svc := services.From(ctx)
	agent := svc.AI.Agent()
	if agent == nil {
		return llm.Reply{}, fmt.Errorf("agent: %w", ai.ErrDisabled)
	}
	messages, err := svc.Store.Messages(ctx, conversation.ID)
	if err != nil {
		return llm.Reply{}, err
	}
	var story *Story
	if conversation.ItemID != nil {
		s, err := LoadStory(ctx, user, *conversation.ItemID)
		if err != nil && !errors.Is(err, ErrNoStory) {
			return llm.Reply{}, err
		}
		if err == nil {
			story = &s
		}
	}

	history := make([]llm.Turn, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case store.RolePerson, store.RoleChoice:
			history = append(history, llm.Turn{Person: true, Text: m.Body})
		case store.RoleAgent, store.RoleQuick:
			history = append(history, llm.Turn{Text: m.Body, Proposals: m.Proposals})
		}
	}
	route := svc.AI.Config.Tasks[ai.TaskAgent]
	// The stories for the proposals are read while the model thinks.
	var labels []string
	if story != nil {
		labels = story.Labels
	}
	stream.WarmSimulator(ctx, user, labels)

	return agent.Reply(ctx, history, tools{user: user, story: story, maxChars: route.Int("max_chars", 6000), sim: &simulator{}})
}
