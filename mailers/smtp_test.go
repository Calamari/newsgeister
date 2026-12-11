package mailers

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"

	"app/internal/smtpfake"
)

func startFake(t *testing.T, options smtpfake.Options) *smtpfake.Server {
	t.Helper()
	server, err := smtpfake.Start(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)

	return server
}

func transportFor(server *smtpfake.Server, encryption Encryption) *SMTP {
	return &SMTP{Host: server.Host, Port: server.Port, Encryption: encryption, Hello: "newsgeister.test", RootCAs: server.CA, Timeout: 5 * time.Second}
}

func sampleEmail() *mail.Email {
	return &mail.Email{
		ID:      "0193b7a2-7c4e-7a11-9a3b-4f2d1e0c9b8a",
		From:    mail.Address{Name: "NewsGeister", Email: "hello@newsgeister.test"},
		ReplyTo: []mail.Address{{Email: "support@newsgeister.test"}},
		To:      []mail.Address{{Name: "Mara", Email: "mara@example.org"}},
		CC:      []mail.Address{{Email: "jonas@example.org"}},
		BCC:     []mail.Address{{Email: "audit@example.org"}},
		Subject: "@lea empfiehlt dir „Brücken“",
		HTML:    "<p>Open the <a href=\"https://newsgeister.test/invites/abc\">invite</a>.</p>",
		Text:    "Open the invite: https://newsgeister.test/invites/abc",
		Headers: map[string]string{
			"List-Unsubscribe":      "<https://newsgeister.test/opt-out/code>",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		},
	}
}

func TestSMTPSendsAProperMIMEMessage(t *testing.T) {
	server := startFake(t, smtpfake.Options{})
	email := sampleEmail()

	if err := transportFor(server, EncryptionNone).Send(context.Background(), email); err != nil {
		t.Fatalf("Send: %v", err)
	}

	got := server.Messages()
	if len(got) != 1 {
		t.Fatalf("messages = %d, want 1", len(got))
	}
	m := got[0]
	if m.Hello != "newsgeister.test" {
		t.Errorf("EHLO %q, want the APP_URL host", m.Hello)
	}
	if m.From != "hello@newsgeister.test" {
		t.Errorf("MAIL FROM %q", m.From)
	}
	if want := "mara@example.org,jonas@example.org,audit@example.org"; strings.Join(m.To, ",") != want {
		t.Errorf("RCPT TO %v, want %s (Bcc in the envelope)", m.To, want)
	}

	msg, err := netmail.ReadMessage(strings.NewReader(string(m.Data)))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	h := msg.Header
	decoded := func(name string) string {
		v, err := new(mime.WordDecoder).DecodeHeader(h.Get(name))
		if err != nil {
			t.Fatalf("decode %s: %v", name, err)
		}
		return v
	}
	for name, want := range map[string]string{
		"Message-Id":            "<" + email.ID + "@newsgeister.test>",
		"From":                  `"NewsGeister" <hello@newsgeister.test>`,
		"Reply-To":              "support@newsgeister.test",
		"Subject":               email.Subject,
		"List-Unsubscribe":      "<https://newsgeister.test/opt-out/code>",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		"Mime-Version":          "1.0",
	} {
		if got := decoded(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(h.Get("To"), "mara@example.org") || !strings.Contains(h.Get("Cc"), "jonas@example.org") {
		t.Errorf("To %q, Cc %q", h.Get("To"), h.Get("Cc"))
	}
	if h.Get("Bcc") != "" || strings.Contains(string(m.Data), "audit@example.org") {
		t.Error("the Bcc address is in the message; it belongs only in the envelope")
	}
	if _, err := netmail.ParseDate(h.Get("Date")); err != nil {
		t.Errorf("Date %q: %v", h.Get("Date"), err)
	}

	mediaType, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("Content-Type %q (%v), want multipart/alternative", h.Get("Content-Type"), err)
	}
	parts := map[string]string{}
	reader := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if enc := part.Header.Get("Content-Transfer-Encoding"); enc != "quoted-printable" {
			t.Errorf("part encoding %q", enc)
		}
		body, _ := io.ReadAll(quotedprintable.NewReader(part))
		kind, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		parts[kind] = string(body)
	}
	if parts["text/plain"] != email.Text || parts["text/html"] != email.HTML {
		t.Errorf("parts = %q", parts)
	}
}

func TestSMTPSwitchesToTLSBeforeAuthenticating(t *testing.T) {
	server := startFake(t, smtpfake.Options{StartTLS: true, Users: map[string]string{"eusend": "eu_test_secret"}})
	transport := transportFor(server, EncryptionSTARTTLS)
	transport.Username, transport.Password = "eusend", "eu_test_secret"

	if err := transport.Send(context.Background(), sampleEmail()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	m := server.Messages()[0]
	if !m.TLS || m.User != "eusend" {
		t.Errorf("TLS %v, user %q; want an encrypted, authenticated session", m.TLS, m.User)
	}
}

func TestSMTPSpeaksTLSFromTheFirstByteAndLogin(t *testing.T) {
	server := startFake(t, smtpfake.Options{Implicit: true, Mechanisms: "LOGIN", Users: map[string]string{"user": "pass"}})
	transport := transportFor(server, EncryptionTLS)
	transport.Username, transport.Password = "user", "pass"

	if err := transport.Send(context.Background(), sampleEmail()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if m := server.Messages()[0]; !m.TLS || m.User != "user" {
		t.Errorf("TLS %v, user %q", m.TLS, m.User)
	}
}

func TestSMTPSendsNothingWithoutStartTLS(t *testing.T) {
	server := startFake(t, smtpfake.Options{Users: map[string]string{"user": "pass"}})
	transport := transportFor(server, EncryptionSTARTTLS)
	transport.Username, transport.Password = "user", "pass"

	err := transport.Send(context.Background(), sampleEmail())
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("Send = %v, want a refusal naming STARTTLS", err)
	}
	if n := len(server.Messages()); n != 0 {
		t.Errorf("%d messages delivered over plain text", n)
	}
}

func TestSMTPRefusesACertificateItCannotVerify(t *testing.T) {
	for _, encryption := range []Encryption{EncryptionTLS, EncryptionSTARTTLS} {
		t.Run(string(encryption), func(t *testing.T) {
			server := startFake(t, smtpfake.Options{Implicit: encryption == EncryptionTLS, StartTLS: true})
			transport := transportFor(server, encryption)
			transport.RootCAs = nil // the system's roots don't know the fake's CA

			err := transport.Send(context.Background(), sampleEmail())
			if err == nil || !strings.Contains(err.Error(), "certificate") {
				t.Fatalf("Send = %v, want a certificate error", err)
			}
			if n := len(server.Messages()); n != 0 {
				t.Errorf("%d messages delivered", n)
			}
		})
	}
}

func TestSMTPRefusalsArePermanentOnlyFor5xxAndCarryNoAddress(t *testing.T) {
	for code, wantPermanent := range map[int]bool{550: true, 451: false} {
		server := startFake(t, smtpfake.Options{Refuse: map[string]int{"jonas@example.org": code}})

		err := transportFor(server, EncryptionNone).Send(context.Background(), sampleEmail())
		var p interface{ Permanent() bool }
		if !errors.As(err, &p) || p.Permanent() != wantPermanent {
			t.Errorf("%d: Send = %v, want permanent %v", code, err, wantPermanent)
		}
		if strings.Contains(err.Error(), "@") || !strings.Contains(err.Error(), "[address]") {
			t.Errorf("%d: error %q quotes an address", code, err)
		}
		if n := len(server.Messages()); n != 0 {
			t.Errorf("%d: %d messages delivered", code, n)
		}
	}
}

func TestSMTPWrongPasswordIsPermanent(t *testing.T) {
	server := startFake(t, smtpfake.Options{StartTLS: true, Users: map[string]string{"user": "right"}})
	transport := transportFor(server, EncryptionSTARTTLS)
	transport.Username, transport.Password = "user", "wrong"

	err := transport.Send(context.Background(), sampleEmail())
	var p interface{ Permanent() bool }
	if !errors.As(err, &p) || !p.Permanent() || !strings.Contains(err.Error(), "AUTH") {
		t.Errorf("Send = %v, want a permanent AUTH error", err)
	}
}

func TestSMTPGivesUpOnAServerThatNeverAnswers(t *testing.T) {
	server := startFake(t, smtpfake.Options{Silent: true})
	transport := transportFor(server, EncryptionNone)
	transport.Timeout = 300 * time.Millisecond

	start := time.Now()
	err := transport.Send(context.Background(), sampleEmail())
	if err == nil {
		t.Fatal("Send succeeded against a silent server")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("Send took %v, want about the 300ms timeout", took)
	}
}

func TestSMTPCheck(t *testing.T) {
	ok := func(change func(*SMTP)) *SMTP {
		s := &SMTP{Host: "smtp.eusend.dev", Port: 465, Encryption: EncryptionTLS, Username: "eusend", Password: "eu_live_x"}
		if change != nil {
			change(s)
		}
		return s
	}
	for name, tc := range map[string]struct {
		smtp       *SMTP
		production bool
		want       string
	}{
		"provider over tls":             {smtp: ok(nil), production: true},
		"provider over starttls":        {smtp: ok(func(s *SMTP) { s.Encryption, s.Port = EncryptionSTARTTLS, 587 }), production: true},
		"mailpit locally":               {smtp: &SMTP{Host: "127.0.0.1", Port: 1125, Encryption: EncryptionNone}},
		"no host":                       {smtp: ok(func(s *SMTP) { s.Host = "" }), want: "MAIL_HOST is empty"},
		"unknown encryption":            {smtp: ok(func(s *SMTP) { s.Encryption = "ssl" }), want: "MAIL_ENCRYPTION is \"ssl\""},
		"user without password":         {smtp: ok(func(s *SMTP) { s.Password = "" }), want: "MAIL_PASSWORD is empty"},
		"password in plain text":        {smtp: ok(func(s *SMTP) { s.Encryption = EncryptionNone }), want: "plain text"},
		"production without encryption": {smtp: ok(func(s *SMTP) { s.Encryption, s.Username, s.Password = EncryptionNone, "", "" }), production: true, want: "production sends only over tls or starttls"},
		"production to localhost":       {smtp: ok(func(s *SMTP) { s.Host = "localhost" }), production: true, want: "MAIL_HOST is localhost"},
		"production to 127.0.0.1":       {smtp: ok(func(s *SMTP) { s.Host = "127.0.0.1" }), production: true, want: "MAIL_HOST is 127.0.0.1"},
		"production to ::1":             {smtp: ok(func(s *SMTP) { s.Host = "::1" }), production: true, want: "this machine"},
		"production to mailpit's port":  {smtp: ok(func(s *SMTP) { s.Port = 1125 }), production: true, want: "Mailpit's port"},
		"production to mailpit default": {smtp: ok(func(s *SMTP) { s.Port = 1025 }), production: true, want: "Mailpit's port"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.smtp.Check(tc.production)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("Check = %v, want nil", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("Check = %v, want an error containing %q", err, tc.want)
			}
		})
	}
}

func TestEnvelopeTakesTheASCIIFormOfTheDomain(t *testing.T) {
	if got := envelope(mail.Address{Email: "mara@bücher.example"}); got != "mara@xn--bcher-kva.example" {
		t.Errorf("envelope = %q", got)
	}
}

func TestInUseCoversTheFailoverOrder(t *testing.T) {
	cases := map[string]struct {
		mailer   string
		failover []string
		want     []string
	}{
		"log":              {mailer: "log", want: []string{"log"}},
		"smtp":             {mailer: "smtp", want: []string{"smtp"}},
		"failover default": {mailer: "failover", want: []string{"failover", "resend", "ses"}},
		"failover listed":  {mailer: "failover", failover: []string{"eusend", "smtp"}, want: []string{"failover", "eusend", "smtp"}},
	}
	for name, tc := range cases {
		used := inUse(configMail(tc.mailer, tc.failover))
		if len(used) != len(tc.want) {
			t.Errorf("%s: in use %v, want %v", name, used, tc.want)
		}
		for _, n := range tc.want {
			if !used[n] {
				t.Errorf("%s: %s not in use", name, n)
			}
		}
	}
}

func configMail(mailer string, failover []string) config.Mail {
	return config.Mail{Mailer: mailer, Failover: failover}
}
