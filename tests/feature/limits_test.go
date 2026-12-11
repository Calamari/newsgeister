package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"app/accounts"
	"app/database/factories"
	"app/models"
	"app/notices"
	"app/tests"
)

// within sends n requests through send, waiting out each per-minute
// throttle of perMinute, and returns the last answer.
func within(client *laraveltest.Client, n, perMinute int, send func(i int) *webtest.Response) *webtest.Response {
	var res *webtest.Response
	for i := range n {
		if i > 0 && i%perMinute == 0 {
			client.Travel(61 * time.Second)
		}
		res = send(i)
	}

	return res
}

func TestSignUpsAreLimitedPerIPADay(t *testing.T) {
	client := tests.New(t)
	// Every attempt counts, valid or not.
	within(client, 20, 5, func(int) *webtest.Response {
		return client.WithoutRedirects().Post("/register", url.Values{"handle": {"x"}}).AssertStatus(http.StatusFound)
	})
	client.Travel(61 * time.Second)
	client.Post("/register", url.Values{"handle": {"x"}}).AssertStatus(http.StatusTooManyRequests)
	client.Travel(24 * time.Hour)
	client.WithoutRedirects().Post("/register", url.Values{"handle": {"x"}}).AssertStatus(http.StatusFound)
}

func TestTheAddressInUseNoteIsLimitedPerAddress(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(u *models.User) { u.Email = "kim@example.com" })
	for range 5 {
		client.Post("/register", signUp("kim_try", "kim@example.com")).AssertRedirect("/email/verify")
		client.Travel(61 * time.Minute)
	}
	if notes := emails.Queued[accounts.AddressInUse](); len(notes) != 3 {
		t.Errorf("queued %d notes in five hours, want 3 (one an hour, three a day)", len(notes))
	}
}

func TestPasswordLinksAreLimitedPerAddressWhetherOrNotItHasAnAccount(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(u *models.User) { u.Email = "lea@example.com" })
	ask := func(email string) {
		t.Helper()
		client.From("/forgot-password").Post("/forgot-password", url.Values{"email": {email}}).
			AssertRedirect("/forgot-password").
			AssertFlash("toast", "If that email has an account, we've sent it a link to reset the password.")
		client.Travel(61 * time.Second)
	}
	sent := func() int { return len(emails.Queued[auth.ResetPasswordEmail]()) }

	for range 4 {
		ask("lea@example.com")
	}
	if n := sent(); n != 3 {
		t.Fatalf("an hour: %d links, want 3", n)
	}
	client.Travel(time.Hour)
	for range 3 {
		ask("lea@example.com")
	}
	if n := sent(); n != 5 {
		t.Errorf("a day: %d links, want 5", n)
	}
	// An address without an account is counted the same way and answered
	// the same: the limit can't tell anyone which addresses have accounts.
	for range 4 {
		ask("nobody@example.com")
	}
	if n := sent(); n != 5 {
		t.Errorf("an unknown address got mail: %d", n)
	}
}

func TestPasswordLinkRequestsAreLimitedPerIPADay(t *testing.T) {
	client := tests.New(t)
	within(client, 30, 5, func(int) *webtest.Response {
		return client.WithoutRedirects().Post("/forgot-password", url.Values{"email": {"not an address"}}).AssertStatus(http.StatusFound)
	})
	client.Travel(61 * time.Second)
	client.Post("/forgot-password", url.Values{"email": {"not an address"}}).AssertStatus(http.StatusTooManyRequests)
}

func TestVerificationLinksAreLimitedPerPersonADay(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified))
	as := client.ActingAs(&user).WithoutRedirects()
	within(client, 10, 6, func(int) *webtest.Response {
		return as.Post("/email/verification-notification", nil).AssertStatus(http.StatusFound)
	})
	client.Travel(61 * time.Second)
	as.Post("/email/verification-notification", nil).AssertStatus(http.StatusTooManyRequests)
	if n := len(emails.Queued[auth.VerificationEmail]()); n == 0 || n > 10 {
		t.Errorf("%d verification emails", n)
	}
}

func TestEmailChangesAreLimitedPerPersonAndPerAddress(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User)
	as := client.ActingAs(&user).From("/settings")
	change := func(email string) *webtest.Response {
		return as.Post("/settings/email", url.Values{"email": {email}, "current_password": {"password"}})
	}

	// One address gets at most three links an hour, answered the same.
	within(client, 4, 5, func(int) *webtest.Response {
		return change("target@example.com").AssertRedirect("/settings")
	})
	if n := len(emails.Queued[accounts.EmailChangeLink]()); n != 3 {
		t.Errorf("%d links to one address in a minute, want 3", n)
	}

	// The person can ask ten times a day in all.
	within(client, 6, 5, func(int) *webtest.Response {
		client.Travel(61 * time.Second)
		return change("other@example.com").AssertRedirect("/settings")
	})
	client.Travel(61 * time.Second)
	change("third@example.com").AssertStatus(http.StatusTooManyRequests)
}

func TestDeletionLinksAreLimitedPerPersonADay(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := person(t, client, "ana", func(u *models.User) { u.Password = nil })
	ask := func() *webtest.Response {
		return client.ActingAs(&ana).From("/settings").Post("/settings/deletion", url.Values{"handle": {"ana"}})
	}
	within(client, 3, 5, func(int) *webtest.Response { return ask().AssertRedirect("/settings") })
	ask().AssertInvalid("handle")
	if n := len(emails.Queued[notices.Email]()); n != 3 {
		t.Errorf("%d links, want 3", n)
	}
	client.Travel(24 * time.Hour)
	ask().AssertRedirect("/settings")
}

func TestAgentMessagesAreLimitedPerMinute(t *testing.T) {
	var replies []func(string) any
	for range 10 {
		replies = append(replies, reply(claudeMessage("end_turn", textBlock("Tell me more."))))
	}
	claude := newFakeClaude(t, replies...)
	client := tests.New(t, claude.env("AGENT_DAILY_MESSAGES", "100"))
	user := client.Create(factories.User)
	reader := client.ActingAs(&user).From("/agent")
	for range 10 {
		reader.PostJSON("/agent/messages", map[string]any{"text": "Less crypto"}).AssertRedirectContains("/agent?conversation=")
	}
	reader.PostJSON("/agent/messages", map[string]any{"text": "Less crypto"}).AssertInvalid("text")
	if len(claude.requests) != 10 {
		t.Errorf("%d model calls", len(claude.requests))
	}
}

func TestActiveLabelsHaveAGlobalCap(t *testing.T) {
	var refused bool
	claude := newFakeClaude(t,
		reply(claudeMessage("tool_use", toolUse("t1", "propose_rules", map[string]any{"proposals": []any{
			cryptoRule(cryptoHype),
		}}))),
		func(request string) any {
			refused = strings.Contains(request, "No new labels can be added right now (at most 14)")
			return claudeMessage("end_turn", textBlock("No new labels can be added right now."))
		},
	)
	client := tests.New(t, claude.env("LABELS_MAX_ACTIVE", "14"))
	user := client.Create(factories.User)
	client.ActingAs(&user).From("/agent").PostJSON("/agent/messages", map[string]any{"text": "No crypto."}).
		AssertRedirectContains("/agent?conversation=")
	if !refused {
		t.Error("a new label was proposed over the cap")
	}
	client.AssertDatabaseCount("labels", 15) // the seeded ones, none new
}
