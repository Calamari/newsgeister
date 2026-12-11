package mailers

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/mail"

	"app/internal/digest"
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

// Send posts the email. A refusal is permanent when the documented status
// says another try can't change it (4xx except 408, 409 and 429); the
// error names eusend's code and message, with addresses redacted.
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
		Timeout(30*time.Second).
		Body(data, "application/json").
		Post(ctx, endpoint+"/emails")
	if err != nil {
		return fmt.Errorf("eusend: couldn't send the email: %s", digest.RedactAddresses(err.Error()))
	}
	if !res.Successful() {
		var refusal struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(res.Body, &refusal)
		message := strings.TrimSpace(refusal.Code + " " + refusal.Error)
		if message == "" {
			message = "no reason given"
		}
		return &mail.RejectedError{Provider: "eusend", Status: res.Status,
			Err: fmt.Errorf("eusend: eusend refused the email with HTTP %d: %s", res.Status, digest.RedactAddresses(message))}
	}

	return nil
}

func eusendBody(ctx context.Context, email *mail.Email) (*eusendRequest, error) {
	body := &eusendRequest{
		From:    email.From.String(),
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

func addressStrings(list []mail.Address) []string {
	if len(list) == 0 {
		return nil
	}
	formatted := make([]string, len(list))
	for i, address := range list {
		formatted[i] = address.String()
	}

	return formatted
}
