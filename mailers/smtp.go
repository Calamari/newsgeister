package mailers

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"
	"golang.org/x/net/idna"

	"app/internal/redact"
)

// Encryption is how the connection to the SMTP server is protected.
type Encryption string

const (
	// EncryptionTLS is TLS from the first byte (SMTPS, usually port 465).
	EncryptionTLS Encryption = "tls"
	// EncryptionSTARTTLS starts in plain text and switches to TLS before
	// anything else is said (usually port 587). A server that doesn't
	// offer the switch gets nothing.
	EncryptionSTARTTLS Encryption = "starttls"
	// EncryptionNone is plain text, for Mailpit on this machine.
	EncryptionNone Encryption = "none"
)

// mailpitPorts are Mailpit's SMTP ports: its default and ours
// (FORWARD_MAILPIT_PORT). Production never sends there.
var mailpitPorts = []int{1025, 1125}

// SMTP hands email to an SMTP submission server: any provider's, or
// Mailpit locally. It is built on net/smtp; the message is the framework's
// own MIME form of the email (mail.Email.MIME), so its Message-ID is the
// email's ID and the digest outbox's retries carry the same one.
type SMTP struct {
	Host       string
	Port       int
	Username   string
	Password   string
	Encryption Encryption
	// Hello is the name the app greets the server with (EHLO): the host
	// of APP_URL.
	Hello string
	// RootCAs checks the server's certificate; nil uses the system's.
	// Only tests set it, to a CA of their own.
	RootCAs *x509.CertPool
	// Timeout bounds one delivery, from connecting to the server's answer
	// to the message.
	Timeout time.Duration
}

// newSMTP reads MAIL_HOST, MAIL_PORT, MAIL_USERNAME, MAIL_PASSWORD and
// MAIL_ENCRYPTION, the names Laravel has always used for SMTP.
func newSMTP(env *config.Env, cfg *config.Config) (mail.Transport, error) {
	t := &SMTP{
		Host:       strings.TrimSpace(env.String("MAIL_HOST", "")),
		Username:   env.String("MAIL_USERNAME", ""),
		Password:   env.String("MAIL_PASSWORD", ""),
		Encryption: Encryption(strings.ToLower(strings.TrimSpace(env.String("MAIL_ENCRYPTION", string(EncryptionSTARTTLS))))),
		Hello:      helloName(cfg.App.URL),
		Timeout:    SendTimeout,
	}
	port := strings.TrimSpace(env.String("MAIL_PORT", ""))
	if port == "" {
		t.Port = t.Encryption.defaultPort()
	} else {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("config: MAIL_PORT is %q, not a port number", port)
		}
		t.Port = n
	}

	return t, t.Check(cfg.App.Env == config.Production)
}

func (e Encryption) defaultPort() int {
	switch e {
	case EncryptionTLS:
		return 465
	case EncryptionNone:
		return 25
	}

	return 587
}

// Check refuses settings that can't work, that would send the password
// in plain text, and, in production, any plain-text connection and
// anything that points at this machine or Mailpit.
func (t *SMTP) Check(production bool) error {
	var errs []error
	if t.Host == "" {
		errs = append(errs, errors.New("config: MAIL_HOST is empty; the smtp mailer needs the SMTP server's name"))
	}
	if !slices.Contains([]Encryption{EncryptionTLS, EncryptionSTARTTLS, EncryptionNone}, t.Encryption) {
		errs = append(errs, fmt.Errorf("config: MAIL_ENCRYPTION is %q; use tls, starttls or none", t.Encryption))
	}
	if t.Username != "" && t.Password == "" {
		errs = append(errs, errors.New("config: MAIL_USERNAME is set but MAIL_PASSWORD is empty"))
	}
	if t.Username != "" && t.Encryption == EncryptionNone && !isLoopback(t.Host) {
		errs = append(errs, errors.New("config: MAIL_ENCRYPTION is none with a MAIL_USERNAME; the password would cross the network in plain text: use tls or starttls"))
	}
	if production {
		if t.Encryption == EncryptionNone {
			errs = append(errs, errors.New("config: MAIL_ENCRYPTION is none; production sends only over tls or starttls"))
		}
		if t.Host != "" && isLoopback(t.Host) {
			errs = append(errs, fmt.Errorf("config: MAIL_HOST is %s, this machine; production sends through the provider's SMTP server, not Mailpit", t.Host))
		}
		if slices.Contains(mailpitPorts, t.Port) {
			errs = append(errs, fmt.Errorf("config: MAIL_PORT is %d, Mailpit's port; production sends through the provider's SMTP server", t.Port))
		}
	}

	return errors.Join(errs...)
}

// Send delivers email in one SMTP session: the envelope sender is the
// From address, the recipients are To, Cc and Bcc (Bcc is not in the
// message's headers). A 5xx answer is permanent, so the queue doesn't
// retry; anything else may be tried again. Errors never carry addresses:
// a server's answer often quotes the recipient.
func (t *SMTP) Send(ctx context.Context, email *mail.Email) error {
	recipients := slices.Concat(email.To, email.CC, email.BCC)
	if len(recipients) == 0 {
		return permanent{errors.New("smtp: the email has no recipients")}
	}
	message, err := email.MIME(ctx)
	if err != nil {
		return err
	}
	message = foldHeaders(message)

	ctx, cancel := context.WithTimeout(ctx, cmpDuration(t.Timeout, SendTimeout))
	defer cancel()
	conn, err := t.dial(ctx)
	if err != nil {
		return failure("connecting to the server", err)
	}
	// Closing the connection ends a session the context gave up on.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, t.Host)
	if err != nil {
		_ = conn.Close()
		return failure("greeting", err)
	}
	defer c.Close()

	if err := t.session(c, email.From, recipients, message); err != nil {
		if ctx.Err() != nil {
			return failure("sending", fmt.Errorf("%w (%w)", err, ctx.Err()))
		}
		return err
	}

	return nil
}

func (t *SMTP) dial(ctx context.Context) (net.Conn, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(t.Host, strconv.Itoa(t.Port)))
	if err != nil || t.Encryption != EncryptionTLS {
		return conn, err
	}
	secure := tls.Client(conn, t.tlsConfig())
	if err := secure.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return secure, nil
}

func (t *SMTP) session(c *smtp.Client, from mail.Address, recipients []mail.Address, message []byte) error {
	if err := c.Hello(t.Hello); err != nil {
		return failure("EHLO", err)
	}
	if t.Encryption == EncryptionSTARTTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return failure("STARTTLS", errors.New("the server doesn't offer STARTTLS, so nothing was sent; check MAIL_ENCRYPTION and MAIL_PORT"))
		}
		if err := c.StartTLS(t.tlsConfig()); err != nil {
			return failure("STARTTLS", err)
		}
	}
	if t.Username != "" {
		auth, err := t.auth(c)
		if err != nil {
			return failure("AUTH", err)
		}
		if err := c.Auth(auth); err != nil {
			return failure("AUTH", err)
		}
	}
	if err := c.Mail(envelope(from)); err != nil {
		return failure("MAIL FROM", err)
	}
	for _, to := range recipients {
		if err := c.Rcpt(envelope(to)); err != nil {
			return failure("RCPT TO", err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return failure("DATA", err)
	}
	if _, err := w.Write(message); err != nil {
		return failure("DATA", err)
	}
	if err := w.Close(); err != nil {
		return failure("DATA", err)
	}
	// The server has taken the message; a failed goodbye changes nothing.
	_ = c.Quit()

	return nil
}

func (t *SMTP) tlsConfig() *tls.Config {
	return &tls.Config{ServerName: t.Host, RootCAs: t.RootCAs, MinVersion: tls.VersionTLS12}
}

// auth picks PLAIN, or LOGIN for servers that offer only that. Both
// refuse to send the password before the connection is encrypted, except
// to this machine.
func (t *SMTP) auth(c *smtp.Client) (smtp.Auth, error) {
	ok, offered := c.Extension("AUTH")
	if !ok {
		return nil, errors.New("the server offers no AUTH, but MAIL_USERNAME is set")
	}
	mechanisms := strings.Fields(strings.ToUpper(offered))
	switch {
	case slices.Contains(mechanisms, "PLAIN"):
		return smtp.PlainAuth("", t.Username, t.Password, t.Host), nil
	case slices.Contains(mechanisms, "LOGIN"):
		return loginAuth{username: t.Username, password: t.Password, host: t.Host}, nil
	}

	return nil, fmt.Errorf("the server offers AUTH %s; the smtp mailer speaks PLAIN and LOGIN", offered)
}

// loginAuth is the LOGIN mechanism, which net/smtp doesn't have and some
// providers still ask for.
type loginAuth struct{ username, password, host string }

func (a loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !isLoopback(server.Name) {
		return "", nil, errors.New("the connection isn't encrypted, so the password isn't sent")
	}
	if server.Name != a.host {
		return "", nil, errors.New("wrong host name")
	}

	return "LOGIN", nil, nil
}

func (a loginAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch prompt := strings.ToLower(string(challenge)); {
	case strings.Contains(prompt, "username"):
		return []byte(a.username), nil
	case strings.Contains(prompt, "password"):
		return []byte(a.password), nil
	}

	return nil, fmt.Errorf("unexpected LOGIN challenge %q", challenge)
}

// smtpError is a failed step of a delivery, with the server's reply code
// when it answered. Its message has every address redacted.
type smtpError struct {
	step    string
	code    int
	message string
}

func (e *smtpError) Error() string {
	return "smtp: " + e.step + ": " + e.message
}

// Permanent is true for a 5xx answer: the server refused for good (an
// unknown mailbox, a sender it won't take, wrong credentials).
func (e *smtpError) Permanent() bool {
	return e.code >= 500 && e.code < 600
}

func failure(step string, err error) error {
	e := &smtpError{step: step, message: redact.Text(err.Error())}
	var reply *textproto.Error
	if errors.As(err, &reply) {
		e.code = reply.Code
	}

	return e
}

// envelope is the address as the SMTP envelope takes it: the domain in
// its ASCII (punycode) form.
func envelope(a mail.Address) string {
	local, domain, ok := strings.Cut(a.Email, "@")
	if !ok {
		return a.Email
	}
	if ascii, err := idna.Lookup.ToASCII(domain); err == nil {
		domain = ascii
	}

	return local + "@" + domain
}

// isLoopback is whether host names this machine: localhost and its
// aliases, a loopback or unspecified address, also in the short and
// numeric IPv4 forms the system resolver takes (127.1, 2130706433,
// 0x7f000001).
func isLoopback(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	switch {
	case host == "localhost", strings.HasSuffix(host, ".localhost"),
		host == "localhost.localdomain", host == "localhost6", host == "localhost6.localdomain6",
		host == "ip6-localhost", host == "ip6-loopback":
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		ip = legacyIPv4(host)
	}

	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// legacyIPv4 reads the forms of an IPv4 address that inet_aton takes
// besides the dotted quad: fewer parts (127.1), and parts in hex (0x7f)
// or octal (0177). Nil when host isn't one.
func legacyIPv4(host string) net.IP {
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return nil
	}
	values := make([]uint64, len(parts))
	for i, part := range parts {
		v, err := strconv.ParseUint(part, 0, 32)
		if err != nil || part == "" {
			return nil
		}
		values[i] = v
	}
	// The last part fills the bytes the others leave.
	last := values[len(values)-1]
	if last >= 1<<(8*(5-len(values))) && len(values) > 1 {
		return nil
	}
	var n uint64
	for _, v := range values[:len(values)-1] {
		if v > 255 {
			return nil
		}
		n = n<<8 | v
	}
	n = n<<(8*(5-len(values))) | last

	return net.IPv4(byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}

// LookupHost resolves a host name for CheckResolved. Tests replace it,
// so that they don't ask DNS.
var LookupHost = net.DefaultResolver.LookupHost

// CheckResolved refuses, in production, a MAIL_HOST whose name resolves
// to this machine (mailpit in a container network, a name in
// /etc/hosts). When the name doesn't resolve now, it logs a warning and
// lets the app start: DNS may be back before the first email.
func (t *SMTP) CheckResolved(ctx context.Context) error {
	if t.Host == "" || net.ParseIP(strings.Trim(t.Host, "[]")) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addresses, err := LookupHost(ctx, t.Host)
	if err != nil {
		slog.WarnContext(ctx, "MAIL_HOST doesn't resolve now; the smtp mailer will try it when it sends.", "host", t.Host, "error", err)
		return nil
	}
	for _, address := range addresses {
		if isLoopback(address) {
			return fmt.Errorf("config: MAIL_HOST is %s, which resolves to %s, this machine; production sends through the provider's SMTP server, not Mailpit", t.Host, address)
		}
	}

	return nil
}

// foldHeaders folds the message's header lines that are longer than 78
// characters at white space (RFC 5322 2.2.3), so none comes near the
// limit of 998: a long subject or name is a run of encoded words with
// spaces between them, and unfolding gives the same header back. A line
// with no space to fold at stays as it is.
func foldHeaders(message []byte) []byte {
	head, body, ok := bytes.Cut(message, []byte("\r\n\r\n"))
	if !ok {
		return message
	}
	var out bytes.Buffer
	out.Grow(len(message) + len(message)/30)
	for i, line := range bytes.Split(head, []byte("\r\n")) {
		if i > 0 {
			out.WriteString("\r\n")
		}
		// The first fold may come only after the header's name.
		start := bytes.IndexByte(line, ':') + 1
		for len(line) > 78 {
			cut := bytes.LastIndexByte(line[:79], ' ')
			if cut <= start {
				next := bytes.IndexByte(line[79:], ' ')
				if next < 0 {
					break
				}
				cut = 79 + next
			}
			out.Write(line[:cut])
			out.WriteString("\r\n")
			line = line[cut:]
			start = 1
		}
		out.Write(line)
	}
	out.WriteString("\r\n\r\n")
	out.Write(body)

	return out.Bytes()
}

// helloName is the host of APP_URL, or localhost without one.
func helloName(appURL string) string {
	u, err := url.Parse(appURL)
	if err != nil || u.Hostname() == "" {
		return "localhost"
	}

	return u.Hostname()
}

func cmpDuration(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}

	return fallback
}
