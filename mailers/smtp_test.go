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
		"production to [::1]":           {smtp: ok(func(s *SMTP) { s.Host = "[::1]" }), production: true, want: "this machine"},
		"production to 127.1":           {smtp: ok(func(s *SMTP) { s.Host = "127.1" }), production: true, want: "this machine"},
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

func TestIsLoopbackKnowsEveryNameOfThisMachine(t *testing.T) {
	for _, host := range []string{
		"localhost", "LOCALHOST", "localhost.", "mail.localhost", "localhost.localdomain", "ip6-localhost", "ip6-loopback",
		"localhost6", "127.0.0.1", "127.0.0.2", "127.1", "127.0.1", "2130706433", "0x7f000001", "0177.0.0.1", "0x7f.1",
		"::1", "[::1]", "::ffff:127.0.0.1", "0.0.0.0", "0", "::",
	} {
		if !isLoopback(host) {
			t.Errorf("isLoopback(%q) = false", host)
		}
	}
	for _, host := range []string{
		"smtp.eusend.dev", "192.0.2.25", "10.0.0.1", "1.2.3.4", "128.1", "2130706431", "256.0.0.1", "127.0.0.1.nip.io", "mailpit", "",
	} {
		if isLoopback(host) {
			t.Errorf("isLoopback(%q) = true", host)
		}
	}
}

// In production a MAIL_HOST that resolves to this machine is refused; one
// that doesn't resolve now isn't.
func TestSMTPCheckResolved(t *testing.T) {
	real := LookupHost
	t.Cleanup(func() { LookupHost = real })
	LookupHost = func(_ context.Context, host string) ([]string, error) {
		switch host {
		case "mailpit":
			return []string{"10.0.0.5", "127.0.0.1"}, nil
		case "smtp.eusend.dev":
			return []string{"192.0.2.25", "2001:db8::25"}, nil
		}
		return nil, errors.New("no such host")
	}
	for host, want := range map[string]string{
		"mailpit":         "MAIL_HOST is mailpit, which resolves to 127.0.0.1",
		"smtp.eusend.dev": "",
		"nowhere.test":    "",
		"192.0.2.25":      "",
	} {
		err := (&SMTP{Host: host}).CheckResolved(context.Background())
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: CheckResolved = %v, want %q", host, err, want)
		}
	}
}

// A long subject or name folds into lines of at most 78 characters, which
// unfold to the same header, and nothing in a name or subject becomes a
// header of its own.
func TestSMTPFoldsLongHeaders(t *testing.T) {
	server := startFake(t, smtpfake.Options{})
	email := sampleEmail()
	email.Subject = strings.Repeat("Ünïcödé story title ", 40) + "\r\nBcc: evil@x.test"
	email.To = []mail.Address{{Name: "@mara\r\nBcc: evil@x.test", Email: "mara@example.org"}, {Name: strings.Repeat("Bérénice ", 60), Email: "b@example.org"}}
	email.Headers["X-Long"] = strings.Repeat("abc ", 300)

	if err := transportFor(server, EncryptionNone).Send(context.Background(), email); err != nil {
		t.Fatalf("Send: %v", err)
	}
	data := string(server.Messages()[0].Data)
	head, _, _ := strings.Cut(data, "\r\n\r\n")
	for line := range strings.SplitSeq(head, "\r\n") {
		// Longer only when one encoded word (at most 75) follows the name.
		_, value, _ := strings.Cut(line, ": ")
		if len(line) > 78 && strings.Contains(strings.TrimSpace(value), " ") || len(line) > 998 {
			t.Errorf("a header line of %d bytes: %.60s…", len(line), line)
		}
		if strings.HasPrefix(strings.ToLower(line), "bcc:") {
			t.Errorf("an injected header: %q", line)
		}
	}
	msg, err := netmail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != email.Subject {
		t.Errorf("Subject unfolds to %q (%v), want %q", subject, err, email.Subject)
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || len(to) != 2 || strings.TrimSpace(to[1].Name) != strings.TrimSpace(email.To[1].Name) || to[1].Address != "b@example.org" {
		t.Errorf("To unfolds to %v (%v)", to, err)
	}
	if got := msg.Header.Get("X-Long"); got != strings.TrimSpace(email.Headers["X-Long"]) {
		t.Errorf("X-Long unfolds to %q", got)
	}
}

func TestFoldHeadersLeavesShortLinesAndTheBody(t *testing.T) {
	message := "Subject: hi\r\nX-Token: " + strings.Repeat("x", 100) + "\r\n\r\n" + strings.Repeat("body ", 40) + "\r\n"
	if got := string(foldHeaders([]byte(message))); got != message {
		t.Errorf("foldHeaders changed %q to %q", message, got)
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

// Two deliveries that time out, ours and the framework's resend or ses
// (30 s), fit in the minute that the framework's mail job and the invite
// job may run: the failover mailer gets to try the second.
func TestTwoTimedOutDeliveriesFitInAMailJob(t *testing.T) {
	if 2*SendTimeout >= time.Minute || SendTimeout+30*time.Second >= time.Minute {
		t.Errorf("SendTimeout %v: two deliveries don't fit in a minute", SendTimeout)
	}
}
