package feature_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/webtest"

	"app/bounces"
	"app/digest"
	"app/internal/domain"
	"app/internal/mailhooks"
	"app/models"
	"app/services"
	"app/tests"
)

// Throwaway signing secrets, made for these tests: Resend's is Svix's
// whsec_ and a base64 key, eusend's a plain string.
var (
	resendHookSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("feature-test key, thirty-two b!!"))
	eusendHookSecret = "feature-test-eusend-signing-secret-0123456789"
	mailHookEnv      = map[string]string{
		"MAIL_RESEND_WEBHOOK_SECRET": resendHookSecret,
		"MAIL_EUSEND_WEBHOOK_SECRET": eusendHookSecret,
	}
)

// mailHookBody is a provider's report in the shape its documentation
// shows (Resend: resend.com/docs/webhooks/emails/bounced and …/complained;
// eusend: eusend.dev/docs/webhooks/events).
func mailHookBody(provider, kind, address string) []byte {
	switch provider + "/" + kind {
	case "resend/bounce":
		return fmt.Appendf(nil, `{"type":"email.bounced","created_at":"2026-12-11T09:00:01.000Z","data":{"email_id":"56761188-7520-42d8-8898-ff6fc54ce618",`+
			`"from":"NewsGeister <hello@news.example.org>","to":[%q],"subject":"Your morning digest",`+
			`"bounce":{"message":"The recipient's mailbox doesn't exist.","subType":"General","type":"Permanent"},"tags":{}}}`, address)
	case "resend/complaint":
		return fmt.Appendf(nil, `{"type":"email.complained","created_at":"2026-12-11T09:00:01.000Z","data":{"email_id":"56761188-7520-42d8-8898-ff6fc54ce618",`+
			`"from":"NewsGeister <hello@news.example.org>","to":[%q],"subject":"Your morning digest","tags":{}}}`, address)
	case "eusend/bounce":
		return fmt.Appendf(nil, `{"type":"email.bounced","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d","bounce_type":"Uncategorized",`+
			`"smtp_code":550,"diagnostic":"5.1.1 user unknown","recipients":[%q],"counts_toward_reputation":true,"tags":{},`+
			`"timestamp":"2026-12-11T09:00:01.000Z"}`, address)
	case "eusend/complaint":
		return fmt.Appendf(nil, `{"type":"email.complained","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d","recipients":[%q],"tags":{},`+
			`"timestamp":"2026-12-11T09:00:01.000Z"}`, address)
	}
	panic("no body for " + provider + "/" + kind)
}

// deliver posts body to the provider's webhook, signed as the provider
// signs it at the given time.
func deliver(t *testing.T, client *laraveltest.Client, provider, id string, at time.Time, body []byte) *webtest.Response {
	t.Helper()

	return deliverSigned(t, client, provider, id, at, body, body)
}

// deliverSigned posts sent with the signature of signed.
func deliverSigned(t *testing.T, client *laraveltest.Client, provider, id string, at time.Time, signed, sent []byte) *webtest.Response {
	t.Helper()
	secret := map[string]string{mailhooks.Resend: resendHookSecret, mailhooks.Eusend: eusendHookSecret}[provider]
	v, err := mailhooks.NewVerifier(provider, secret)
	if err != nil {
		t.Fatal(err)
	}
	header := http.Header{}
	if err := v.Sign(header, id, at.Unix(), signed); err != nil {
		t.Fatal(err)
	}
	c := client.NewBrowser()
	for name := range header {
		c = c.WithHeader(name, header.Get(name))
	}

	return c.PostBody("/webhooks/mail/"+provider, "application/json", sent)
}

func bounceEvents(t *testing.T, client *laraveltest.Client) int {
	t.Helper()
	n, err := db.SelectOne[int](client.Context(), `select coalesce(sum(events), 0)::int from email_bounces`)
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// account is a person whose address has its keyed hash, as every account
// made by sign-up has (the factory leaves it out).
func account(t *testing.T, client *laraveltest.Client, handle string) models.User {
	t.Helper()
	u := person(t, client, handle)
	ctx := client.Context()
	if err := services.From(ctx).Store.SetEmailHMAC(ctx, u.ID, domain.EmailHMAC(services.From(ctx).Social.EmailKey, u.Email)); err != nil {
		t.Fatal(err)
	}

	return u
}

func email(mailable, to string) *mail.Email {
	return &mail.Email{MailableName: mailable, To: []mail.Address{{Email: to}}}
}

// A hard bounce stops the digest, invites and every other email to the
// address; the call is checked, and the same call twice counts once.
func TestAHardBounceFromEachProviderStopsMailToTheAddress(t *testing.T) {
	for _, provider := range []string{mailhooks.Resend, mailhooks.Eusend} {
		t.Run(provider, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(mailHookEnv))
			ctx := client.Context()
			ana := account(t, client, "ana")
			turnOn(t, client, ana.ID, digest.Choice{})
			body := mailHookBody(provider, "bounce", "Ana@Example.com")

			// A wrong signature, a changed body and an old call are refused.
			deliverSigned(t, client, provider, "msg_1", time.Now(), mailHookBody(provider, "bounce", "bob@example.com"), body).
				AssertStatus(http.StatusUnauthorized)
			client.NewBrowser().WithHeader("webhook-id", "msg_1").WithHeader("svix-id", "msg_1").
				WithHeader("webhook-timestamp", fmt.Sprint(time.Now().Unix())).WithHeader("svix-timestamp", fmt.Sprint(time.Now().Unix())).
				WithHeader("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString([]byte("not the signature, 32 bytes long"))).
				WithHeader("svix-signature", "v1,"+base64.StdEncoding.EncodeToString([]byte("not the signature, 32 bytes long"))).
				PostBody("/webhooks/mail/"+provider, "application/json", body).AssertStatus(http.StatusUnauthorized)
			deliver(t, client, provider, "msg_old", time.Now().Add(-10*time.Minute), body).AssertStatus(http.StatusUnauthorized)
			client.AssertDatabaseEmpty("email_bounces")
			if s := digestSettings(t, client, ana.ID); !s.Enabled {
				t.Fatal("a refused call turned the digest off")
			}

			deliver(t, client, provider, "msg_1", time.Now(), body).AssertOK()
			client.AssertDatabaseHas("email_bounces", db.Values{"kind": "bounce", "provider": provider})
			client.AssertDatabaseCount("email_suppressions", 1)
			if s := digestSettings(t, client, ana.ID); s.Enabled || s.SuppressedReason != "bounce" {
				t.Errorf("the digest after a bounce: enabled %v, reason %q", s.Enabled, s.SuppressedReason)
			}
			for _, mailable := range []string{"notices.Email", "privacy.Farewell", "digest.Email", "social.InviteEmail"} {
				if bounces.Hold(ctx, email(mailable, "ana@example.com")) == "" {
					t.Errorf("%s to an address that bounced goes out", mailable)
				}
			}
			// What lets a person back in, and the admins' alerts, always go.
			for _, mailable := range []string{"accounts.ResetPasswordEmail", "accounts.VerificationEmail", "accounts.EmailChangeLink", "monitoring.Alert"} {
				if reason := bounces.Hold(ctx, email(mailable, "ana@example.com")); reason != "" {
					t.Errorf("%s to an address that bounced is held: %s", mailable, reason)
				}
			}
			if bounces.Hold(ctx, email("notices.Email", "bob@example.com")) != "" {
				t.Error("mail to another address is held")
			}

			// The provider's retry, or a replay within the time window, of
			// the same call changes nothing.
			deliver(t, client, provider, "msg_1", time.Now(), body).AssertOK()
			if n := bounceEvents(t, client); n != 1 {
				t.Errorf("the same call twice counted %d times", n)
			}
			if n, err := db.SelectOne[int](ctx, `select count(*)::int from mail_webhook_deliveries where provider = $1`, provider); err != nil || n != 1 {
				t.Errorf("deliveries taken: %d, %v", n, err)
			}
			// No address is stored, only its keyed hash.
			client.AssertDatabaseMissing("email_bounces", db.Values{"provider": "ana@example.com"})
		})
	}
}

// A complaint stops the digest and invites; what the person asks for and
// security notices still reach them.
func TestAComplaintFromEachProviderStopsTheDigestAndInvitesOnly(t *testing.T) {
	for _, provider := range []string{mailhooks.Resend, mailhooks.Eusend} {
		t.Run(provider, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(mailHookEnv))
			ctx := client.Context()
			ana := account(t, client, "ana")
			turnOn(t, client, ana.ID, digest.Choice{})

			deliver(t, client, provider, "msg_c", time.Now(), mailHookBody(provider, "complaint", "ana@example.com")).AssertOK()
			client.AssertDatabaseHas("email_bounces", db.Values{"kind": "complaint"})
			client.AssertDatabaseCount("email_suppressions", 1)
			if s := digestSettings(t, client, ana.ID); s.Enabled || s.SuppressedReason != "complaint" {
				t.Errorf("the digest after a complaint: enabled %v, reason %q", s.Enabled, s.SuppressedReason)
			}
			for mailable, held := range map[string]bool{
				"digest.Email": true, "social.InviteEmail": true,
				"accounts.ResetPasswordEmail": false, "notices.Email": false, "accounts.VerificationEmail": false,
			} {
				if got := bounces.Hold(ctx, email(mailable, "ana@example.com")) != ""; got != held {
					t.Errorf("%s after a complaint: held %v, want %v", mailable, got, held)
				}
			}
			// Settings says nothing about bouncing: the address works.
			client.ActingAs(&ana).Get("/settings").AssertOK().AssertProp("emailBounces", false)
		})
	}
}

// eusend reports a refusal about the sender (reputation, a blocklist) as
// a bounce that doesn't count towards the address: it stays.
func TestAnEusendBounceAboutTheSenderLeavesTheAddress(t *testing.T) {
	client := tests.New(t, laraveltest.Env(mailHookEnv))
	body := []byte(`{"type":"email.bounced","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d","bounce_type":"Uncategorized",` +
		`"smtp_code":554,"diagnostic":"rejected due to poor reputation","recipients":["ana@example.com"],` +
		`"counts_toward_reputation":false,"tags":{},"timestamp":"2026-12-11T09:00:01.000Z"}`)
	deliver(t, client, mailhooks.Eusend, "msg_rep", time.Now(), body).AssertOK()
	client.AssertDatabaseEmpty("email_bounces")
}

func TestAMailWebhookWithoutASecretDoesNotExist(t *testing.T) {
	client := tests.New(t)
	client.PostBody("/webhooks/mail/resend", "application/json", []byte(`{}`)).AssertNotFound()
	client.PostBody("/webhooks/mail/postmark", "application/json", []byte(`{}`)).AssertNotFound()
}

// Settings tells a person whose address bounces, and lets them try it
// again; the next bounce puts it back.
func TestSettingsSaysTheAddressBouncesUntilThePersonTriesItAgain(t *testing.T) {
	client := tests.New(t, laraveltest.Env(mailHookEnv))
	ana := account(t, client, "ana")
	client.ActingAs(&ana).Get("/settings").AssertOK().AssertProp("emailBounces", false)

	deliver(t, client, mailhooks.Resend, "msg_b", time.Now(), mailHookBody(mailhooks.Resend, "bounce", "ana@example.com")).AssertOK()
	client.ActingAs(&ana).Get("/settings").AssertOK().AssertProp("emailBounces", true)

	client.ActingAs(&ana).From("/settings").Delete("/settings/email/bounce").AssertRedirect("/settings")
	client.ActingAs(&ana).Get("/settings").AssertOK().AssertProp("emailBounces", false)
	if bounces.Hold(client.Context(), email("notices.Email", "ana@example.com")) != "" {
		t.Error("mail is still held after the person tried their address again")
	}
	// Signed out, nothing happens.
	client.NewBrowser().Delete("/settings/email/bounce").AssertRedirect("/login")
}
