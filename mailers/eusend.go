package mailers

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/mail"

	"app/internal/redact"
)

// Eusend sends through eusend's HTTP API (POST https://api.eusend.dev/emails,
// https://eusend.dev/docs/emails/send). The email's ID goes as the
// Idempotency-Key, so a retry of the same email (the digest outbox) is
// sent once. eusend writes the Message-ID itself.
//
// Opens and clicks are never tracked: the request turns both off, whatever
// the account's default.
type Eusend struct {
	// Key is an API key, eu_live_… or eu_test_… (test keys deliver
	// nothing). A sending_access key is enough.
	Key string
	// Endpoint is the API's address; empty is https://api.eusend.dev.
	// Only tests change it.
	Endpoint string
}

// newEusend reads MAIL_EUSEND_KEY.
func newEusend(env *config.Env, cfg *config.Config) (mail.Transport, error) {
	t := &Eusend{Key: strings.TrimSpace(env.String("MAIL_EUSEND_KEY", ""))}

	return t, t.Check(cfg.App.Env == config.Production)
}

// Check refuses a missing key, and in production a test key, whose email
// eusend accepts and never delivers.
func (t *Eusend) Check(production bool) error {
	switch {
	case t.Key == "":
		return errors.New("config: MAIL_EUSEND_KEY is empty; the eusend mailer needs an API key")
	case production && strings.HasPrefix(t.Key, "eu_test_"):
		return errors.New("config: MAIL_EUSEND_KEY is a test key (eu_test_…); eusend delivers nothing sent with it, so production takes only a live key")
	}

	return nil
}

type eusendRequest struct {
	From        string             `json:"from"`
	To          []string           `json:"to"`
	CC          []string           `json:"cc,omitempty"`
	BCC         []string           `json:"bcc,omitempty"`
	ReplyTo     []string           `json:"reply_to,omitempty"`
	Subject     string             `json:"subject,omitempty"`
	HTML        string             `json:"html,omitempty"`
	Text        string             `json:"text,omitempty"`
	Headers     map[string]string  `json:"headers,omitempty"`
	Tags        []eusendTag        `json:"tags,omitempty"`
	Attachments []eusendAttachment `json:"attachments,omitempty"`
	TrackOpens  bool               `json:"track_opens"`
	TrackClicks bool               `json:"track_clicks"`
}

type eusendTag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type eusendAttachment struct {
	Filename    string `json:"filename"`
	Content     string `json:"content,omitempty"`
	Path        string `json:"path,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	ContentID   string `json:"content_id,omitempty"`
}

// Send posts the email. eusend's code says whether another try can
// change a refusal (eusendTemporary); the error names the code and
// eusend's message, with addresses redacted.
func (t *Eusend) Send(ctx context.Context, email *mail.Email) error {
	if t.Key == "" {
		return permanent{errors.New("eusend: the mailer has no API key: set MAIL_EUSEND_KEY")}
	}
	body, err := eusendBody(ctx, email)
	if err != nil {
		return err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}

	endpoint := strings.TrimRight(t.Endpoint, "/")
	if endpoint == "" {
		endpoint = "https://api.eusend.dev"
	}
	res, err := httpclient.Token(t.Key).
		Header("Idempotency-Key", email.ID).
		AcceptJSON().
		Timeout(SendTimeout).
		Body(data, "application/json").
		Post(ctx, endpoint+"/emails")
	if err != nil {
		return fmt.Errorf("eusend: couldn't send the email: %s", redact.Text(err.Error()))
	}
	if res.Successful() {
		return nil
	}

	var refusal struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(res.Body, &refusal)
	message := strings.TrimSpace(refusal.Code + " " + refusal.Error)
	if message == "" {
		message = "no reason given"
	}
	temporary, why := eusendTemporary(res.Status, refusal.Code)
	e := &eusendError{
		RejectedError: &mail.RejectedError{Provider: "eusend", Status: res.Status,
			Err: fmt.Errorf("eusend: eusend refused the email with HTTP %d: %s", res.Status, redact.Text(message))},
		Code:       refusal.Code,
		temporary:  temporary,
		retryAfter: retryAfter(res.Header.Get("Retry-After"), time.Now()),
	}
	if why != "" {
		slog.WarnContext(ctx, "eusend refused an email for now; it is tried again later.",
			"code", refusal.Code, "why", why, "retry_after", e.retryAfter)
	}

	return e
}

// eusendTemporary says whether eusend may take the email on another try,
// by the code of its refusal (https://eusend.dev/docs/errors), and, for
// a refusal of the whole account, why: someone has to look at the
// account, and the email waits until then.
//
// A CONFLICT (409) is final: the Idempotency-Key matched an earlier
// request that eusend can't tell apart, and trying again with the same
// key can't change that; the email's ID, which is the key, stays the
// same on every try.
func eusendTemporary(status int, code string) (temporary bool, why string) {
	switch code {
	case "RATE_LIMITED", "INTERNAL_ERROR", "ATTACHMENT_STORAGE_ERROR":
		return true, ""
	case "SERVICE_PAUSED":
		return true, "eusend paused sending for everyone for a while"
	case "SENDING_SUSPENDED":
		return true, "eusend suspended the account's sending (bounces or complaints, or a review); support@eusend.dev reviews it"
	case "ACCOUNT_RESTRICTED":
		return true, "eusend holds the account for a review before it sends; support@eusend.dev reviews it"
	case "WORKSPACE_INACTIVE":
		return true, "the eusend workspace has no active subscription"
	case "DAILY_LIMIT_EXCEEDED":
		return true, "the account's daily send ceiling is reached; it resets at midnight UTC"
	case "MONTHLY_LIMIT_EXCEEDED":
		return true, "the account's monthly send budget is reached"
	case "CONFLICT", "UNAUTHORIZED", "FORBIDDEN", "NOT_FOUND", "VALIDATION_ERROR", "BAD_REQUEST",
		"PAYLOAD_TOO_LARGE", "PLAN_LIMIT_EXCEEDED", "DOMAIN_NOT_VERIFIED", "ALL_SUPPRESSED",
		"RECIPIENT_DOMAIN_UNDELIVERABLE", "SENDER_NOT_PERMITTED", "LIST_SEND_HELD", "BROADCAST_HELD":
		return false, ""
	}
	// A code eusend added later: by the status, but a 409 is still final.
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500, ""
}

// eusendError is eusend's refusal. Its Permanent decides whether the
// queue tries the email again; a wait eusend asks for (Retry-After) is
// waited out before that, as for any 429.
type eusendError struct {
	*mail.RejectedError
	// Code is eusend's code, such as RATE_LIMITED.
	Code       string
	temporary  bool
	retryAfter time.Duration
}

func (e *eusendError) Permanent() bool { return !e.temporary }

func (e *eusendError) Unwrap() error { return e.RejectedError }

// StatusCode and Header are how the queue learns of a wait: it releases
// the job for Retry-After seconds when the status is 429. eusend sends
// Retry-After with RATE_LIMITED; a temporary refusal of another status
// that names a wait is a 429 in effect.
func (e *eusendError) StatusCode() int {
	if e.temporary && e.retryAfter > 0 {
		return http.StatusTooManyRequests
	}

	return e.Status
}

func (e *eusendError) Header() http.Header {
	h := http.Header{}
	if e.temporary && e.retryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(int(e.retryAfter.Round(time.Second)/time.Second)))
	}

	return h
}

// retryAfter reads Retry-After, in seconds or as an HTTP date; 0 when
// there is none.
func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		return max(time.Duration(seconds)*time.Second, 0)
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(at.Sub(now).Round(time.Second), 0)
	}

	return 0
}

func eusendBody(ctx context.Context, email *mail.Email) (*eusendRequest, error) {
	body := &eusendRequest{
		From:    mail.Address{Name: email.From.Name, Email: envelope(email.From)}.String(),
		To:      addressStrings(email.To),
		CC:      addressStrings(email.CC),
		BCC:     addressStrings(email.BCC),
		ReplyTo: addressStrings(email.ReplyTo),
		Subject: email.Subject,
		HTML:    email.HTML,
		Text:    email.Text,
		Headers: email.Headers,
	}
	for _, name := range slices.Sorted(maps.Keys(email.Tags)) {
		body.Tags = append(body.Tags, eusendTag{Name: name, Value: email.Tags[name]})
	}
	remaining := int64(mail.AttachmentLimit)
	for _, file := range email.Attachments {
		entry := eusendAttachment{Filename: file.Name(), ContentType: file.ContentType(), ContentID: file.ContentID(), Path: file.URL()}
		if entry.Path == "" {
			data, err := file.Read(ctx)
			if err != nil {
				return nil, err
			}
			if remaining -= int64(len(data)); remaining < 0 {
				return nil, permanent{fmt.Errorf("eusend: the attachment %s takes the email's attachments over %d MiB", file.Name(), mail.AttachmentLimit>>20)}
			}
			entry.Content = base64.StdEncoding.EncodeToString(data)
		}
		body.Attachments = append(body.Attachments, entry)
	}

	return body, nil
}

// addressStrings is the bare addresses, the domain in its ASCII form:
// eusend takes a display name only on from ("Name <a@b>"), and a user's
// name in to is their @handle, which it would refuse.
func addressStrings(list []mail.Address) []string {
	if len(list) == 0 {
		return nil
	}
	formatted := make([]string, len(list))
	for i, address := range list {
		formatted[i] = envelope(address)
	}

	return formatted
}
