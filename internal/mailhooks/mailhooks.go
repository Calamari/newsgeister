// Package mailhooks reads the bounce and complaint webhooks of the mail
// providers we send through: it checks a delivery's signature and age, and
// turns its body into the events the app acts on. Resend signs with Svix
// (svix-* headers, a whsec_ secret), eusend with the same Standard Webhooks
// scheme under webhook-* headers and a secret used as it is. Both are
// checked by the Standard Webhooks library, which Svix wrote.
package mailhooks

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"
)

// Providers are the providers whose webhooks the app takes.
const (
	Resend = "resend"
	Eusend = "eusend"
)

// Kind is what happened to an email.
type Kind string

const (
	// Bounce is a permanent refusal by the recipient's server (a hard
	// bounce). A temporary one is retried by the provider and isn't
	// reported as a bounce by either provider.
	Bounce Kind = "bounce"
	// Complaint is the recipient marking the email as spam.
	Complaint Kind = "complaint"
	// Failed is an email the provider didn't send for a reason of its own
	// (a quota, say): nothing about the address, so it is only logged.
	Failed Kind = "failed"
)

// Event is one bounce or complaint, for its recipients; a failure carries
// the provider's reason instead.
type Event struct {
	Kind       Kind
	Recipients []string
	Reason     string
}

// Delivery is a checked webhook call: its ID (the same on every retry of
// the same message, so a second arrival can be told apart) and its events.
type Delivery struct {
	ID     string
	Events []Event
}

// ErrSignature is a delivery whose signature or timestamp doesn't check
// out: wrong secret, changed body, or older (or newer) than five minutes.
var ErrSignature = errors.New("mailhooks: the signature or timestamp doesn't check out")

// ErrSecret is a secret that can't be a provider's signing secret.
var ErrSecret = errors.New("mailhooks: the signing secret isn't valid")

// Verifier checks one provider's deliveries.
type Verifier struct {
	provider string
	hook     *standardwebhooks.Webhook
}

// NewVerifier is the verifier of provider's deliveries signed with secret,
// as the provider's dashboard or API shows it.
func NewVerifier(provider, secret string) (*Verifier, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, ErrSecret
	}
	var hook *standardwebhooks.Webhook
	var err error
	switch provider {
	case Resend:
		// Svix: whsec_ and the key in base64.
		if !strings.HasPrefix(secret, "whsec_") {
			return nil, fmt.Errorf("%w: Resend's starts with whsec_", ErrSecret)
		}
		if _, decodeErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_")); decodeErr != nil {
			return nil, fmt.Errorf("%w: the part after whsec_ isn't base64", ErrSecret)
		}
		hook, err = standardwebhooks.NewWebhook(secret)
	case Eusend:
		// eusend's documentation signs with the secret as it is.
		hook, err = standardwebhooks.NewWebhookRaw([]byte(secret))
	default:
		return nil, fmt.Errorf("mailhooks: unknown provider %q", provider)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSecret, err)
	}

	return &Verifier{provider: provider, hook: hook}, nil
}

// Verify checks the delivery's signature and that its timestamp is within
// five minutes of now, and reads its events. Events of other types (sent,
// delivered, opened) give a delivery without events.
func (v *Verifier) Verify(header http.Header, body []byte) (Delivery, error) {
	h := standardHeader(v.provider, header)
	if err := v.hook.Verify(body, h); err != nil {
		return Delivery{}, fmt.Errorf("%w (%v)", ErrSignature, err)
	}
	var events []Event
	var err error
	switch v.provider {
	case Resend:
		events, err = parseResend(body)
	case Eusend:
		events, err = parseEusend(body)
	}
	if err != nil {
		return Delivery{}, err
	}

	return Delivery{ID: h.Get(standardwebhooks.HeaderWebhookID), Events: events}, nil
}

// Sign signs body as the provider would at the given Unix time, for tests
// and the smoke run's fake deliveries.
func (v *Verifier) Sign(header http.Header, id string, unix int64, body []byte) error {
	sig, err := v.hook.Sign(id, time.Unix(unix, 0), body)
	if err != nil {
		return err
	}
	prefix := "webhook-"
	if v.provider == Resend {
		prefix = "svix-"
	}
	header.Set(prefix+"id", id)
	header.Set(prefix+"timestamp", fmt.Sprint(unix))
	header.Set(prefix+"signature", sig)

	return nil
}

// standardHeader is the delivery's headers under the Standard Webhooks
// names: Svix sends the same values as svix-id, svix-timestamp and
// svix-signature.
func standardHeader(provider string, header http.Header) http.Header {
	if provider != Resend {
		return header
	}
	h := http.Header{}
	for _, name := range []string{"id", "timestamp", "signature"} {
		h.Set("webhook-"+name, header.Get("svix-"+name))
	}

	return h
}

// parseResend reads Resend's email.bounced, email.complained,
// email.suppressed and email.failed: {"type": "email.bounced",
// "created_at": …, "data": {"email_id": …, "to": […], "bounce": {"type":
// "Permanent", "subType": …}}}. A bounce that isn't Permanent changes
// nothing. A suppressed email (the address is on the account's
// suppression list after an earlier bounce or complaint) counts as a hard
// bounce; a failed one ("failed": {"reason": …}) is only logged. Resend
// gives no recipient of its own for a bounce: "to" is documented as the
// impacted recipients, and every one of them is taken.
func parseResend(body []byte) ([]Event, error) {
	var payload struct {
		Type string `json:"type"`
		Data struct {
			To     []string `json:"to"`
			Bounce *struct {
				Type string `json:"type"`
			} `json:"bounce"`
			Failed struct {
				Reason string `json:"reason"`
			} `json:"failed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("mailhooks: Resend's body isn't the JSON we expect: %w", err)
	}
	switch payload.Type {
	case "email.bounced":
		if payload.Data.Bounce == nil || !strings.EqualFold(payload.Data.Bounce.Type, "Permanent") {
			return nil, nil
		}
		return []Event{{Kind: Bounce, Recipients: payload.Data.To}}, nil
	case "email.complained":
		return []Event{{Kind: Complaint, Recipients: payload.Data.To}}, nil
	case "email.suppressed":
		return []Event{{Kind: Bounce, Recipients: payload.Data.To}}, nil
	case "email.failed":
		return []Event{{Kind: Failed, Reason: payload.Data.Failed.Reason}}, nil
	}

	return nil, nil
}

// parseEusend reads eusend's email.bounced and email.complained, flat
// objects: {"type": "email.bounced", "email_id": …, "recipients": […],
// "bounce_type": …, "counts_toward_reputation": true, …}. eusend reports
// only permanent bounces as email.bounced (a temporary failure is
// email.delivery_delayed); counts_toward_reputation false means the
// refusal was about the sender (reputation, a blocklist), not the
// address, so the address stays. email.suppressed (the address is on
// eusend's suppression list) counts as a hard bounce; email.failed
// ({"reason": …}) is only logged.
func parseEusend(body []byte) ([]Event, error) {
	var payload struct {
		Type                   string   `json:"type"`
		Recipients             []string `json:"recipients"`
		CountsTowardReputation *bool    `json:"counts_toward_reputation"`
		Reason                 string   `json:"reason"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("mailhooks: eusend's body isn't the JSON we expect: %w", err)
	}
	switch payload.Type {
	case "email.bounced":
		if payload.CountsTowardReputation != nil && !*payload.CountsTowardReputation {
			return nil, nil
		}
		return []Event{{Kind: Bounce, Recipients: payload.Recipients}}, nil
	case "email.complained":
		return []Event{{Kind: Complaint, Recipients: payload.Recipients}}, nil
	case "email.suppressed":
		return []Event{{Kind: Bounce, Recipients: payload.Recipients}}, nil
	case "email.failed":
		return []Event{{Kind: Failed, Reason: payload.Reason}}, nil
	}

	return nil, nil
}
