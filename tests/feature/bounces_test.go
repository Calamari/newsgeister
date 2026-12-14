package feature_test

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	"app/admin"
	"app/bounces"
	"app/digest"
	"app/internal/domain"
	"app/internal/mailhooks"
	"app/internal/store"
	"app/mailers"
	"app/monitoring"
	"app/services"
	"app/tests"
)

// recordingMail is a mail transport that records what it sends and
// refuses whatever goes to an address in refuse.
type recordingMail struct {
	mu     sync.Mutex
	sent   []*mail.Email
	refuse []string
}

func (m *recordingMail) Send(_ context.Context, email *mail.Email) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.Contains(m.refuse, email.To[0].Email) {
		return fmt.Errorf("421 try again later")
	}
	m.sent = append(m.sent, email)

	return nil
}

// to lists the mailables sent to address.
func (m *recordingMail) to(address string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var names []string
	for _, e := range m.sent {
		if e.To[0].Email == address {
			names = append(names, e.MailableName)
		}
	}

	return names
}

// withMail is a client whose mail goes through transport, behind the
// bounces' hold.
func withMail(t *testing.T, transport *recordingMail, env map[string]string) *laraveltest.Client {
	t.Helper()
	env["MAIL_MAILER"] = "recording"

	return tests.NewWith(t, func(o *laravel.Options) {
		register := o.Register
		o.Register = func(app *laravel.Registrar) error {
			if err := register(app); err != nil {
				return err
			}
			app.Mailer("recording", mailers.Held{Next: transport, Hooks: mailers.Hooks{Hold: bounces.Hold}})
			return nil
		}
	}, laraveltest.Env(env))
}

func withHookEnv() map[string]string {
	env := map[string]string{}
	for k, v := range mailHookEnv {
		env[k] = v
	}

	return env
}

// A complaint stops the digest; the person turning it back on in Settings
// is their own opt-in, and the digest goes to them again (invites don't).
// A new complaint stops it again.
func TestTurningTheDigestBackOnAfterAComplaintLetsItThrough(t *testing.T) {
	client := tests.New(t, laraveltest.Env(mailHookEnv))
	ctx := client.Context()
	ana := account(t, client, "ana")
	turnOn(t, client, ana.ID, digest.Choice{})
	deliver(t, client, mailhooks.Resend, "msg_c1", time.Now(), mailHookBody(mailhooks.Resend, "complaint", "ana@example.com")).AssertOK()
	if bounces.Hold(ctx, email("digest.Email", "ana@example.com")) == "" {
		t.Fatal("the digest goes out right after the complaint")
	}

	turnOn(t, client, ana.ID, digest.Choice{Minute: 8 * 60})
	if s := digestSettings(t, client, ana.ID); !s.Enabled || s.SuppressedReason != "" || s.NextAt == nil {
		t.Fatalf("turning it on didn't take: %+v", s)
	}
	if reason := bounces.Hold(ctx, email("digest.Email", "ana@example.com")); reason != "" {
		t.Errorf("the digest the person turned back on is held: %q", reason)
	}
	if bounces.Hold(ctx, email("social.InviteEmail", "ana@example.com")) == "" {
		t.Error("invites go out again after the person turned the digest on")
	}

	deliver(t, client, mailhooks.Resend, "msg_c2", time.Now(), mailHookBody(mailhooks.Resend, "complaint", "ana@example.com")).AssertOK()
	if bounces.Hold(ctx, email("digest.Email", "ana@example.com")) == "" {
		t.Error("a second complaint lets the digest through")
	}
	if s := digestSettings(t, client, ana.ID); s.Enabled || s.SuppressedReason != "complaint" {
		t.Errorf("after a second complaint: %+v", s)
	}
}

// "Try my address again" turns back on the digest the bounce turned off,
// on the schedule it had; a digest the person had turned off stays off.
func TestTryingTheAddressAgainTurnsTheDigestBackOn(t *testing.T) {
	client := tests.New(t, laraveltest.Env(mailHookEnv))
	ana := account(t, client, "ana")
	turnOn(t, client, ana.ID, digest.Choice{Minute: 6 * 60, WeekdaysOnly: true})
	deliver(t, client, mailhooks.Resend, "msg_b1", time.Now(), mailHookBody(mailhooks.Resend, "bounce", "ana@example.com")).AssertOK()
	if s := digestSettings(t, client, ana.ID); s.Enabled || s.SuppressedReason != "bounce" {
		t.Fatalf("after the bounce: %+v", s)
	}

	client.ActingAs(&ana).From("/settings").Delete("/settings/email/bounce").AssertRedirect("/settings")
	s := digestSettings(t, client, ana.ID)
	if !s.Enabled || s.SuppressedReason != "" || s.NextAt == nil || s.Minute != 6*60 || !s.WeekdaysOnly {
		t.Errorf("after trying the address again: %+v", s)
	}

	bob := account(t, client, "bob")
	turnOn(t, client, bob.ID, digest.Choice{})
	if err := digest.Unsubscribe(client.Context(), bob.ID); err != nil {
		t.Fatal(err)
	}
	deliver(t, client, mailhooks.Resend, "msg_b2", time.Now(), mailHookBody(mailhooks.Resend, "bounce", "bob@example.com")).AssertOK()
	client.ActingAs(&bob).From("/settings").Delete("/settings/email/bounce").AssertRedirect("/settings")
	if s := digestSettings(t, client, bob.ID); s.Enabled || s.SuppressedReason != "" {
		t.Errorf("a digest the person had turned off: %+v", s)
	}
}

// A hard bounce never locks a person out: the password reset reaches the
// address (it may work again), and the answer is the same as for an
// address we don't know. Other email to it is still held.
func TestAPasswordResetReachesAnAddressThatBounced(t *testing.T) {
	transport := &recordingMail{}
	client := withMail(t, transport, withHookEnv())
	ana := account(t, client, "ana")
	deliver(t, client, mailhooks.Resend, "msg_b", time.Now(), mailHookBody(mailhooks.Resend, "bounce", "ana@example.com")).AssertOK()

	bounced := client.NewBrowser().WithoutRedirects().Post("/forgot-password", url.Values{"email": {"ana@example.com"}})
	unknown := client.NewBrowser().WithoutRedirects().Post("/forgot-password", url.Values{"email": {"nobody@example.com"}})
	bounced.AssertRedirect("/")
	unknown.AssertRedirect("/")
	if got := transport.to("ana@example.com"); !slices.Equal(got, []string{"accounts.ResetPasswordEmail"}) {
		t.Errorf("sent to the bounced address: %v", got)
	}

	if err := mail.To(mail.Addr(ana.Email)).Send(client.Context(), digest.Email{}); err != nil {
		t.Fatal(err)
	}
	if got := transport.to("ana@example.com"); len(got) != 1 {
		t.Errorf("a digest reached the bounced address: %v", got)
	}
}

// email.suppressed counts as a hard bounce, email.failed is only logged.
func TestASuppressedEmailCountsAsABounceAndAFailedOneChangesNothing(t *testing.T) {
	client := tests.New(t, laraveltest.Env(mailHookEnv))
	account(t, client, "ana")
	failed := []byte(`{"type":"email.failed","created_at":"2026-12-11T09:00:01.000Z","data":{"email_id":"56761188-7520-42d8-8898-ff6fc54ce618",` +
		`"from":"NewsGeister <hello@news.example.org>","to":["ana@example.com"],"subject":"Your morning digest",` +
		`"failed":{"reason":"reached_daily_quota"},"tags":{}}}`)
	deliver(t, client, mailhooks.Resend, "msg_f", time.Now(), failed).AssertOK()
	client.AssertDatabaseEmpty("email_bounces")

	suppressed := []byte(`{"type":"email.suppressed","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d",` +
		`"recipients":["ana@example.com"],"tags":{},"timestamp":"2026-12-11T09:00:01.000Z"}`)
	deliver(t, client, mailhooks.Eusend, "msg_s", time.Now(), suppressed).AssertOK()
	client.AssertDatabaseHas("email_bounces", db.Values{"kind": "bounce", "provider": mailhooks.Eusend})
}

// A report job that runs again (a worker died after it went through)
// counts the report once.
func TestARetriedReportJobCountsOnce(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	key := services.From(ctx).Social.EmailKey
	job := bounces.Record{Provider: mailhooks.Resend, Kind: string(mailhooks.Bounce), Event: "msg_1#0",
		Addresses: [][]byte{domain.EmailHMAC(key, "ana@example.com")}}
	for range 2 {
		if err := job.Handle(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := bounceEvents(t, client); n != 1 {
		t.Errorf("events counted: %d", n)
	}
	counts, err := services.From(ctx).Store.MailCountsSince(ctx, client.Now().Add(-time.Hour))
	if err != nil || counts.Bounced != 1 {
		t.Errorf("bounces counted: %+v, %v", counts, err)
	}
}

// An admin clears a person's bounce on /admin/people, and an operator with
// bounces:forget; both turn the digest the bounce stopped back on.
func TestAnAdminOrAnOperatorClearsABounce(t *testing.T) {
	client := tests.New(t, laraveltest.Env(mailHookEnv))
	ana := account(t, client, "ana")
	turnOn(t, client, ana.ID, digest.Choice{})
	bounce := func(id string) {
		deliver(t, client, mailhooks.Resend, id, time.Now(), mailHookBody(mailhooks.Resend, "bounce", "ana@example.com")).AssertOK()
	}
	bounce("msg_1")
	admin := asAdmin(client)
	admin.Get("/admin/people").AssertOK().AssertProp("people.1.handle", "ana").AssertProp("people.1.bounces", true)
	client.ActingAs(&ana).Delete(fmt.Sprintf("/admin/people/%d/bounce", ana.ID)).AssertNotFound()

	admin.From("/admin/people").Delete(fmt.Sprintf("/admin/people/%d/bounce", ana.ID)).AssertRedirect("/admin/people")
	admin.Get("/admin/people").AssertOK().AssertProp("people.1.bounces", false)
	if bounces.Hold(client.Context(), email("notices.Email", "ana@example.com")) != "" {
		t.Error("mail is still held after an admin cleared the bounce")
	}
	if s := digestSettings(t, client, ana.ID); !s.Enabled {
		t.Errorf("the digest after an admin cleared the bounce: %+v", s)
	}
	admin.Delete("/admin/people/999999/bounce").AssertNotFound()

	bounce("msg_2")
	client.Command("bounces:forget @ana").AssertSuccessful().AssertErrorOutputContains("@ana")
	if bounces.Hold(client.Context(), email("notices.Email", "ana@example.com")) != "" {
		t.Error("mail is still held after bounces:forget")
	}
	client.Command("bounces:forget @ana").AssertSuccessful().AssertErrorOutputContains("nothing to do")
	client.Command("bounces:forget @nobody").AssertFailed()
}

func TestTheAlertMailableIsNamedAsBouncesKnowsIt(t *testing.T) {
	if got := fmt.Sprintf("%T", monitoring.Alert{}); got != bounces.AlertMailable {
		t.Errorf("monitoring's alert is %s, bounces lets %s through", got, bounces.AlertMailable)
	}
}

// monitor:check emails each admin on their own: one whose email fails is
// tried again on the next check, without mailing the others twice; it
// reaches an admin whose address bounced, and /admin says so when every
// admin's did.
func TestMonitorCheckTriesAFailedAdminAgainAlone(t *testing.T) {
	transport := &recordingMail{refuse: []string{"bea@example.com"}}
	client := withMail(t, transport, withHookEnv())
	ada := account(t, client, "ada")
	bea := account(t, client, "bea")
	for _, id := range []int64{ada.ID, bea.ID} {
		if _, err := db.Exec(client.Context(), `update users set is_admin = true where id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	setMail(t, client, store.MailCounts{Sent: 1000, Bounced: 50})
	client.Command("monitor:check").AssertFailed()
	if got := transport.to("ada@example.com"); len(got) != 1 {
		t.Fatalf("ada got %v", got)
	}

	transport.mu.Lock()
	transport.refuse = nil
	transport.mu.Unlock()
	client.Travel(5 * time.Minute)
	client.Command("monitor:check").AssertSuccessful()
	if got := transport.to("ada@example.com"); len(got) != 1 {
		t.Errorf("ada was mailed again: %v", got)
	}
	if got := transport.to("bea@example.com"); len(got) != 1 {
		t.Errorf("bea, tried again: %v", got)
	}

	// Every admin's address bounced: the alerts still go, and /admin says
	// they may not arrive.
	for i, address := range []string{"ada@example.com", "bea@example.com"} {
		deliver(t, client, mailhooks.Resend, fmt.Sprintf("msg_%d", i), time.Now(), mailHookBody(mailhooks.Resend, "bounce", address)).AssertOK()
	}
	state, err := admin.Load(client.Context(), client.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(state.Warnings(), func(w admin.Warning) bool { return w.Key == "admins-unreachable" }) {
		t.Errorf("no warning that every admin's address bounced: %+v", state.Warnings())
	}
	setMail(t, client, store.MailCounts{Sent: 1000})
	client.Travel(5 * time.Minute)
	client.Command("monitor:check").AssertSuccessful()
	for _, address := range []string{"ada@example.com", "bea@example.com"} {
		got := transport.to(address)
		if len(got) < 2 || !strings.HasSuffix(got[len(got)-1], "monitoring.Alert") {
			t.Errorf("%s after its bounce: %v", address, got)
		}
	}
}
