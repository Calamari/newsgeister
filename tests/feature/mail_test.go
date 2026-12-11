package feature_test

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	netmail "net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/queuetest"

	"app/bootstrap"
	"app/digest"
	core "app/internal/digest"
	"app/internal/smtpfake"
	"app/mailers"
	"app/tests"
)

// smtpApp is the app sending through the SMTP mailer to a fake server, as
// it sends to Mailpit locally.
func smtpApp(t *testing.T, env map[string]string) (*laraveltest.Client, *smtpfake.Server) {
	t.Helper()
	server, err := smtpfake.Start(smtpfake.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	vars := map[string]string{"MAIL_MAILER": "smtp", "MAIL_HOST": server.Host, "MAIL_PORT": strconv.Itoa(server.Port),
		"MAIL_ENCRYPTION": "none", "MAIL_FROM_ADDRESS": "hello@newsgeister.test"}
	for k, v := range env {
		vars[k] = v
	}

	return tests.New(t, laraveltest.Env(vars)), server
}

func parsed(t *testing.T, m smtpfake.Message) *netmail.Message {
	t.Helper()
	msg, err := netmail.ReadMessage(strings.NewReader(string(m.Data)))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}

	return msg
}

func TestSigningUpSendsTheVerificationEmailOverSMTP(t *testing.T) {
	client, server := smtpApp(t, nil)

	client.Post("/register", signUp("night_owl", "Owl@Example.com")).AssertRedirect("/email/verify")

	got := server.Messages()
	if len(got) != 1 || strings.Join(got[0].To, ",") != "owl@example.com" || got[0].From != "hello@newsgeister.test" {
		t.Fatalf("messages %+v, want the verification email to owl@example.com", got)
	}
	msg := parsed(t, got[0])
	if !strings.HasPrefix(msg.Header.Get("Message-Id"), "<") || !strings.HasSuffix(msg.Header.Get("Message-Id"), "@newsgeister.test>") {
		t.Errorf("Message-ID %q", msg.Header.Get("Message-Id"))
	}
	body, _ := io.ReadAll(msg.Body)
	if !strings.Contains(string(body), "/email/verify/") {
		t.Error("the email has no verification link")
	}
}

func TestAnInviteGoesOutOverSMTPWithItsUnsubscribeHeaders(t *testing.T) {
	client, server := smtpApp(t, nil)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Library becomes a repair café")

	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Emails: []string{"new.person@example.org"}})

	got := server.Messages()
	if len(got) != 1 || strings.Join(got[0].To, ",") != "new.person@example.org" {
		t.Fatalf("messages %+v, want one invite", got)
	}
	h := parsed(t, got[0]).Header
	if h.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || !strings.Contains(h.Get("List-Unsubscribe"), "/opt-out/") {
		t.Errorf("List-Unsubscribe %q, List-Unsubscribe-Post %q", h.Get("List-Unsubscribe"), h.Get("List-Unsubscribe-Post"))
	}
	if !strings.Contains(h.Get("Subject"), "mara") {
		t.Errorf("Subject %q", h.Get("Subject"))
	}
}

// The digest outbox keeps the email with its ID; the SMTP message carries
// that ID as its Message-ID, so a delivery tried again after a refusal is
// the same message.
func TestTheDigestGoesOutOverSMTPWithTheOutboxID(t *testing.T) {
	client, server := smtpApp(t, nil)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	queuetest.New(client, queuetest.Only(digest.Send{}))
	runScheduler(t, client)
	day, _ := core.ParseDay("2026-12-10")

	server.Refuse(map[string]int{ana.Email: 451})
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err == nil {
		t.Fatal("a refused delivery returned no error")
	}
	var stored []byte
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select email from digest_sends where user_id = $1 and status = 'sending'`, ana.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var outbox struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(stored, &outbox); err != nil || outbox.ID == "" {
		t.Fatalf("stored email: %v", err)
	}

	server.Refuse(nil)
	client.TravelTo(berlinMorning.Add(time.Hour))
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err != nil {
		t.Fatal(err)
	}
	got := server.Messages()
	if len(got) != 1 {
		t.Fatalf("messages %d, want the digest once", len(got))
	}
	h := parsed(t, got[0]).Header
	if want := "<" + outbox.ID + "@newsgeister.test>"; h.Get("Message-Id") != want {
		t.Errorf("Message-ID %q, want the outbox's %q", h.Get("Message-Id"), want)
	}
	if h.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || !strings.Contains(h.Get("List-Unsubscribe"), "/digest/unsubscribe/") {
		t.Errorf("List-Unsubscribe %q", h.Get("List-Unsubscribe"))
	}
}

func TestTheDigestPreviewGoesToMailpitLocally(t *testing.T) {
	client, server := smtpApp(t, map[string]string{"APP_ENV": "local"})
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(2)...)
	client.TravelTo(berlinMorning)

	client.Command("digest:preview ana").AssertSuccessful().AssertErrorOutputContains("to the smtp mailer")
	if n := len(server.Messages()); n != 1 {
		t.Errorf("messages %d, want the preview", n)
	}
}

func TestPreviewsGoToTheLogUnlessTheMailStaysOnThisMachine(t *testing.T) {
	for want, env := range map[string]map[string]string{
		"smtp": {"MAIL_HOST": "127.0.0.1"},
		"log ": {"MAIL_HOST": "smtp.eusend.dev"},
	} {
		if got := mailers.PreviewMailer(config.NewEnv(env), "smtp"); got != strings.TrimSpace(want) {
			t.Errorf("%v: preview mailer %q, want %q", env, got, want)
		}
	}
	if got := mailers.PreviewMailer(config.NewEnv(nil), "eusend"); got != "log" {
		t.Errorf("eusend: preview mailer %q, want log", got)
	}
}

// productionEnv is what production needs to start apart from mail.
func productionEnv(mail map[string]string) map[string]string {
	env := map[string]string{"RAW_HTML_DISK": "s3", "AWS_BUCKET": "raw", "QUEUE_CONNECTION": "discard",
		"EMAIL_HMAC_KEY": "base64:b3duLWtleS1mb3ItZW1haWwtaG1hY3MuLi4uLi4uLi4uLi4="}
	for k, v := range mail {
		env[k] = v
	}

	return env
}

func TestProductionStartsWithEveryFrameworkMailerAndNoSMTPSettings(t *testing.T) {
	for _, mailer := range []string{"", "log", "resend", "ses", "failover"} {
		t.Run(mailer, func(t *testing.T) {
			options := bootstrap.Options()
			options.Env = config.NewEnv(productionEnv(map[string]string{"MAIL_MAILER": mailer}))
			app, err := laravel.New(options)
			if err != nil {
				t.Fatalf("laravel.New: %v", err)
			}
			_ = app.Close()
		})
	}
}

func TestProductionRefusesSMTPThatIsntSafe(t *testing.T) {
	smtp := map[string]string{"MAIL_MAILER": "smtp", "MAIL_HOST": "smtp.eusend.dev", "MAIL_PORT": "465", "MAIL_ENCRYPTION": "tls",
		"MAIL_USERNAME": "eusend", "MAIL_PASSWORD": "eu_live_x"}
	for name, tc := range map[string]struct {
		change map[string]string
		want   string
	}{
		"plain text":           {change: map[string]string{"MAIL_ENCRYPTION": "none", "MAIL_USERNAME": "", "MAIL_PASSWORD": ""}, want: "MAIL_ENCRYPTION is none"},
		"mailpit":              {change: map[string]string{"MAIL_HOST": "127.0.0.1", "MAIL_PORT": "1125"}, want: "MAIL_HOST is 127.0.0.1"},
		"localhost":            {change: map[string]string{"MAIL_HOST": "localhost"}, want: "MAIL_HOST is localhost"},
		"no host":              {change: map[string]string{"MAIL_HOST": ""}, want: "MAIL_HOST is empty"},
		"failover to mailpit":  {change: map[string]string{"MAIL_MAILER": "failover", "MAIL_FAILOVER": "smtp,resend", "MAIL_PORT": "1025"}, want: "Mailpit's port"},
		"an eusend test key":   {change: map[string]string{"MAIL_MAILER": "eusend", "MAIL_EUSEND_KEY": "eu_test_x"}, want: "MAIL_EUSEND_KEY is a test key"},
		"eusend without a key": {change: map[string]string{"MAIL_MAILER": "eusend"}, want: "MAIL_EUSEND_KEY is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			env := productionEnv(smtp)
			for k, v := range tc.change {
				env[k] = v
			}
			options := bootstrap.Options()
			options.Env = config.NewEnv(env)
			app, err := laravel.New(options)
			if err == nil {
				_ = app.Close()
				t.Fatalf("laravel.New succeeded, want an error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "eu_live_x") {
				t.Errorf("error = %v, want %q and no password", err, tc.want)
			}
		})
	}

	options := bootstrap.Options()
	options.Env = config.NewEnv(productionEnv(smtp))
	app, err := laravel.New(options)
	if err != nil {
		t.Fatalf("a provider over TLS: laravel.New: %v", err)
	}
	_ = app.Close()
}

// An unused driver with wrong settings doesn't stop the app, and says why
// when something sends through it.
func TestAnUnusedMailerWithoutSettingsFailsOnlyWhenUsed(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"MAIL_MAILER": "log", "MAIL_HOST": ""}))
	err := mail.Use("smtp").To(mail.Addr("ana@example.org")).Send(client.Context(), mail.Message{Subject: "Hi", Text: "Hi"})
	var p interface{ Permanent() bool }
	if err == nil || !strings.Contains(err.Error(), "MAIL_HOST is empty") || !errors.As(err, &p) || !p.Permanent() {
		t.Errorf("send through an unset smtp = %v, want a permanent error naming MAIL_HOST", err)
	}
}

// eusendServer answers POST /emails as eusend's API does
// (https://eusend.dev/docs/emails/send), from the status given.
type eusendServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []eusendRequest
	status   int
	answer   string
}

type eusendRequest struct {
	Auth, Idempotency, ContentType string
	Body                           map[string]any
}

func newEusendServer(t *testing.T) *eusendServer {
	s := &eusendServer{status: http.StatusCreated, answer: `{"id":"9a8b7c6d-5e4f-4a3b-8c1d-0e9f8a7b6c5d"}`}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/emails" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		s.mu.Lock()
		s.requests = append(s.requests, eusendRequest{Auth: r.Header.Get("Authorization"), Idempotency: r.Header.Get("Idempotency-Key"),
			ContentType: r.Header.Get("Content-Type"), Body: body})
		status, answer := s.status, s.answer
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(s.Close)

	return s
}

func eusendEmail() *mail.Email {
	return &mail.Email{
		ID:      "0193b7a2-7c4e-7a11-9a3b-4f2d1e0c9b8a",
		From:    mail.Address{Name: "NewsGeister", Email: "hello@newsgeister.test"},
		To:      []mail.Address{{Email: "mara@example.org"}},
		BCC:     []mail.Address{{Email: "audit@example.org"}},
		Subject: "Your morning",
		HTML:    "<p>Hi</p>",
		Text:    "Hi",
		Headers: map[string]string{"List-Unsubscribe": "<https://newsgeister.test/u/x>", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"},
		Tags:    map[string]string{"category": "digest"},
	}
}

func TestEusendPostsTheEmailWithItsIDAsTheIdempotencyKey(t *testing.T) {
	client := tests.New(t)
	server := newEusendServer(t)
	transport := &mailers.Eusend{Key: "eu_test_key", Endpoint: server.URL}

	if err := transport.Send(client.Context(), eusendEmail()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(server.requests) != 1 {
		t.Fatalf("requests %d", len(server.requests))
	}
	r := server.requests[0]
	if r.Auth != "Bearer eu_test_key" || r.Idempotency != "0193b7a2-7c4e-7a11-9a3b-4f2d1e0c9b8a" || r.ContentType != "application/json" {
		t.Errorf("headers: auth %q, idempotency %q, content type %q", r.Auth, r.Idempotency, r.ContentType)
	}
	b := r.Body
	headers, _ := b["headers"].(map[string]any)
	if b["from"] != `"NewsGeister" <hello@newsgeister.test>` || b["subject"] != "Your morning" || b["html"] != "<p>Hi</p>" || b["text"] != "Hi" ||
		headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || b["track_opens"] != false || b["track_clicks"] != false {
		t.Errorf("body %v", b)
	}
	to, _ := b["to"].([]any)
	bcc, _ := b["bcc"].([]any)
	if len(to) != 1 || len(bcc) != 1 || b["cc"] != nil {
		t.Errorf("to %v, cc %v, bcc %v", b["to"], b["cc"], b["bcc"])
	}
	tags, _ := b["tags"].([]any)
	if len(tags) != 1 {
		t.Errorf("tags %v", b["tags"])
	}
}

func TestEusendRefusalsArePermanentOnlyWhenTheyCantChange(t *testing.T) {
	client := tests.New(t)
	server := newEusendServer(t)
	transport := &mailers.Eusend{Key: "eu_test_key", Endpoint: server.URL}

	for status, tc := range map[int]struct {
		answer    string
		permanent bool
	}{
		422: {answer: `{"error":"All recipients (mara@example.org) are suppressed","code":"ALL_SUPPRESSED"}`, permanent: true},
		401: {answer: `{"error":"Invalid API key","code":"UNAUTHORIZED"}`, permanent: true},
		429: {answer: `{"error":"Too many requests","code":"RATE_LIMITED"}`, permanent: false},
		500: {answer: `{"error":"Unexpected","code":"INTERNAL_ERROR"}`, permanent: false},
	} {
		server.mu.Lock()
		server.status, server.answer = status, tc.answer
		server.mu.Unlock()
		err := transport.Send(client.Context(), eusendEmail())
		var p interface{ Permanent() bool }
		if err == nil || !errors.As(err, &p) || p.Permanent() != tc.permanent {
			t.Errorf("%d: Send = %v, want permanent %v", status, err, tc.permanent)
			continue
		}
		if strings.Contains(err.Error(), "mara@example.org") || !strings.Contains(err.Error(), strconv.Itoa(status)) {
			t.Errorf("%d: error %q", status, err)
		}
	}
}

func TestEusendNeedsAKey(t *testing.T) {
	client := tests.New(t)
	err := (&mailers.Eusend{}).Send(client.Context(), eusendEmail())
	if err == nil || !strings.Contains(err.Error(), "MAIL_EUSEND_KEY") {
		t.Errorf("Send = %v", err)
	}
}
