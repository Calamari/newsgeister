package mailhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

// The bodies follow the providers' documented examples: Resend's
// https://resend.com/docs/webhooks/emails/bounced, …/complained,
// …/suppressed and …/failed, eusend's https://eusend.dev/docs/webhooks/events.
const (
	resendBounced = `{"type":"email.bounced","created_at":"2026-11-22T23:41:12.126Z","data":{` +
		`"broadcast_id":"8b146471-e88e-4322-86af-016cd36fd216","created_at":"2026-11-22T23:41:11.894Z",` +
		`"email_id":"56761188-7520-42d8-8898-ff6fc54ce618","message_id":"<111-222-333@email.example.com>",` +
		`"from":"Acme <onboarding@resend.dev>","to":["delivered@resend.dev"],"subject":"Sending this example",` +
		`"template_id":"43f68331-0622-4e15-8202-246a0388854b","bounce":{"message":"The recipient's email address is on ` +
		`the suppression list because it has a recent history of producing hard bounces.","subType":"Suppressed",` +
		`"type":"Permanent"},"tags":{"category":"confirm_email"}}}`
	resendTemporary  = `{"type":"email.bounced","created_at":"2026-11-22T23:41:12.126Z","data":{"email_id":"x","to":["a@example.com"],"bounce":{"type":"Temporary","subType":"MailboxFull"}}}`
	resendComplained = `{"type":"email.complained","created_at":"2026-11-22T23:41:12.126Z","data":{` +
		`"broadcast_id":"8b146471-e88e-4322-86af-016cd36fd216","created_at":"2026-11-22T23:41:11.894Z",` +
		`"email_id":"56761188-7520-42d8-8898-ff6fc54ce618","message_id":"<111-222-333@email.example.com>",` +
		`"from":"Acme <onboarding@resend.dev>","to":["delivered@resend.dev"],"subject":"Sending this example",` +
		`"template_id":"43f68331-0622-4e15-8202-246a0388854b","tags":{"category":"confirm_email"}}}`
	resendSuppressed = `{"type":"email.suppressed","created_at":"2026-11-22T23:41:12.126Z","data":{` +
		`"broadcast_id":"8b146471-e88e-4322-86af-016cd36fd216","created_at":"2026-11-22T23:41:11.894Z",` +
		`"email_id":"56761188-7520-42d8-8898-ff6fc54ce618","from":"Acme <onboarding@resend.dev>",` +
		`"to":["delivered@resend.dev"],"subject":"Sending this example","template_id":"43f68331-0622-4e15-8202-246a0388854b",` +
		`"suppressed":{"message":"This email address is on your account's suppression list.","type":"OnAccountSuppressionList"},` +
		`"tags":{"category":"confirm_email"}}}`
	resendFailed = `{"type":"email.failed","created_at":"2026-11-22T23:41:12.126Z","data":{` +
		`"broadcast_id":"8b146471-e88e-4322-86af-016cd36fd216","created_at":"2026-11-22T23:41:11.894Z",` +
		`"email_id":"56761188-7520-42d8-8898-ff6fc54ce618","from":"Acme <onboarding@resend.dev>",` +
		`"to":["delivered@resend.dev"],"subject":"Sending this example","template_id":"43f68331-0622-4e15-8202-246a0388854b",` +
		`"failed":{"reason":"reached_daily_quota"},"tags":{"category":"confirm_email"}}}`
	resendDelivered = `{"type":"email.delivered","created_at":"2026-11-22T23:41:12.126Z","data":{"email_id":"x","to":["a@example.com"]}}`

	eusendBounced = `{"type":"email.bounced","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d","bounce_type":"Uncategorized",` +
		`"smtp_code":550,"diagnostic":"5.1.1 user unknown","recipients":["alice@example.com"],` +
		`"counts_toward_reputation":true,"tags":{},"timestamp":"2026-05-20T10:00:03.000Z"}`
	eusendReputation = `{"type":"email.bounced","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d","bounce_type":"Uncategorized",` +
		`"smtp_code":554,"diagnostic":"Your access to this mail system has been rejected due to poor reputation of a domain used in message transfer",` +
		`"recipients":["alice@example.com"],"counts_toward_reputation":false,"tags":{},"timestamp":"2026-05-20T10:00:03.000Z"}`
	eusendComplained = `{"type":"email.complained","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d",` +
		`"recipients":["alice@example.com"],"tags":{},"timestamp":"2026-05-20T10:00:03.000Z"}`
	eusendSuppressed = `{"type":"email.suppressed","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d",` +
		`"recipients":["alice@example.com"],"tags":{},"timestamp":"2026-05-20T10:00:03.000Z"}`
	eusendFailed = `{"type":"email.failed","email_id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d",` +
		`"reason":"daily quota reached","tags":{},"timestamp":"2026-05-20T10:00:03.000Z"}`
	eusendTest = `{"type":"webhook.test","webhook_id":"a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d","timestamp":"2026-05-20T10:00:00.000Z"}`
)

// resendSecret is a throwaway Svix-style secret made for these tests.
var resendSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("a test key of thirty-two bytes!!"))

const eusendSecret = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789ABC"

// sign follows each provider's documentation, not the library: Svix
// signs "id.timestamp.body" with the base64-decoded part after whsec_;
// eusend with its secret as it is; both send "v1," and the base64 HMAC.
func sign(provider, id string, unix int64, body string) http.Header {
	key := []byte(eusendSecret)
	prefix := "webhook-"
	if provider == Resend {
		key, _ = base64.StdEncoding.DecodeString(resendSecret[len("whsec_"):])
		prefix = "svix-"
	}
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s.%d.%s", id, unix, body)
	h := http.Header{}
	h.Set(prefix+"id", id)
	h.Set(prefix+"timestamp", fmt.Sprint(unix))
	h.Set(prefix+"signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))

	return h
}

func verifier(t *testing.T, provider string) *Verifier {
	t.Helper()
	secret := eusendSecret
	if provider == Resend {
		secret = resendSecret
	}
	v, err := NewVerifier(provider, secret)
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func TestEachProvidersSignatureChecksOut(t *testing.T) {
	now := time.Now().Unix()
	for _, c := range []struct {
		provider, body string
		want           []Event
	}{
		{Resend, resendBounced, []Event{{Kind: Bounce, Recipients: []string{"delivered@resend.dev"}}}},
		{Resend, resendComplained, []Event{{Kind: Complaint, Recipients: []string{"delivered@resend.dev"}}}},
		{Resend, resendSuppressed, []Event{{Kind: Bounce, Recipients: []string{"delivered@resend.dev"}}}},
		{Resend, resendFailed, []Event{{Kind: Failed, Reason: "reached_daily_quota"}}},
		{Resend, resendTemporary, nil},
		{Resend, resendDelivered, nil},
		{Eusend, eusendBounced, []Event{{Kind: Bounce, Recipients: []string{"alice@example.com"}}}},
		{Eusend, eusendComplained, []Event{{Kind: Complaint, Recipients: []string{"alice@example.com"}}}},
		{Eusend, eusendSuppressed, []Event{{Kind: Bounce, Recipients: []string{"alice@example.com"}}}},
		{Eusend, eusendFailed, []Event{{Kind: Failed, Reason: "daily quota reached"}}},
		{Eusend, eusendReputation, nil},
		{Eusend, eusendTest, nil},
	} {
		d, err := verifier(t, c.provider).Verify(sign(c.provider, "msg_1", now, c.body), []byte(c.body))
		if err != nil {
			t.Errorf("%s %.40s: %v", c.provider, c.body, err)
			continue
		}
		if d.ID != "msg_1" || !slices.EqualFunc(d.Events, c.want, func(a, b Event) bool {
			return a.Kind == b.Kind && slices.Equal(a.Recipients, b.Recipients) && a.Reason == b.Reason
		}) {
			t.Errorf("%s %.40s: %+v, want %+v", c.provider, c.body, d, c.want)
		}
	}
}

func TestAWrongSignatureIsRefused(t *testing.T) {
	now := time.Now().Unix()
	for _, provider := range []string{Resend, Eusend} {
		body := eusendBounced
		if provider == Resend {
			body = resendBounced
		}
		h := sign(provider, "msg_1", now, body)
		cases := map[string]func() (http.Header, string){
			"changed body": func() (http.Header, string) { return h, body + " " },
			"other id": func() (http.Header, string) {
				o := h.Clone()
				for k := range o {
					if len(k) > 3 && k[len(k)-3:] == "-Id" {
						o.Set(k, "msg_2")
					}
				}
				return o, body
			},
			"no headers":     func() (http.Header, string) { return http.Header{}, body },
			"other provider": func() (http.Header, string) { return sign(other(provider), "msg_1", now, body), body },
		}
		for name, c := range cases {
			header, b := c()
			if _, err := verifier(t, provider).Verify(header, []byte(b)); !errors.Is(err, ErrSignature) {
				t.Errorf("%s, %s: %v, want ErrSignature", provider, name, err)
			}
		}
	}
}

func TestAnOldOrFutureDeliveryIsRefused(t *testing.T) {
	for _, provider := range []string{Resend, Eusend} {
		for _, at := range []time.Duration{-6 * time.Minute, -time.Hour, 6 * time.Minute} {
			unix := time.Now().Add(at).Unix()
			h := sign(provider, "msg_1", unix, eusendComplained)
			if _, err := verifier(t, provider).Verify(h, []byte(eusendComplained)); !errors.Is(err, ErrSignature) {
				t.Errorf("%s at %v: %v, want ErrSignature", provider, at, err)
			}
		}
	}
}

func TestSignMakesWhatVerifyAccepts(t *testing.T) {
	for _, provider := range []string{Resend, Eusend} {
		v := verifier(t, provider)
		h := http.Header{}
		if err := v.Sign(h, "msg_9", time.Now().Unix(), []byte(eusendComplained)); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Verify(h, []byte(eusendComplained)); err != nil {
			t.Errorf("%s: %v", provider, err)
		}
	}
}

func TestSecretsAreChecked(t *testing.T) {
	for _, c := range []struct{ provider, secret string }{
		{Resend, ""}, {Resend, "not-whsec"}, {Resend, "whsec_%%%"}, {Eusend, "  "}, {"postmark", "x"},
	} {
		if _, err := NewVerifier(c.provider, c.secret); err == nil {
			t.Errorf("%s %q: accepted", c.provider, c.secret)
		}
	}
}

func other(provider string) string {
	if provider == Resend {
		return Eusend
	}
	return Resend
}
