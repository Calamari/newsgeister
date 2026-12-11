// Package smtpfake is an SMTP server for tests: it listens on 127.0.0.1,
// takes what a client sends and keeps it in memory, and delivers nothing.
// It speaks EHLO, STARTTLS, TLS from the first byte, AUTH PLAIN and
// LOGIN, MAIL, RCPT, DATA, RSET, NOOP and QUIT, enough to check what a
// mailer puts on the wire. Its certificates come from a CA it makes for
// itself (CA), which only the tests trust.
package smtpfake

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options shape the server.
type Options struct {
	// Implicit is TLS from the first byte (SMTPS).
	Implicit bool
	// StartTLS offers STARTTLS.
	StartTLS bool
	// Users are the accepted AUTH credentials; with any, MAIL needs AUTH.
	Users map[string]string
	// Mechanisms are the AUTH mechanisms offered (default PLAIN LOGIN).
	Mechanisms string
	// Refuse answers RCPT TO for these addresses with the code given
	// (such as 550 or 451), quoting the address as real servers do.
	Refuse map[string]int
	// Silent never greets: a client waits until it gives up.
	Silent bool
}

// Message is one delivery as the server saw it.
type Message struct {
	Hello string
	From  string
	To    []string
	Data  []byte
	// TLS is whether the session was encrypted when DATA came.
	TLS bool
	// User is who authenticated, empty without AUTH.
	User string
}

// Server is a running fake.
type Server struct {
	Host string
	Port int
	// CA verifies the server's certificate.
	CA *x509.CertPool

	options  Options
	listener net.Listener
	tls      *tls.Config

	mu       sync.Mutex
	messages []Message
	wg       sync.WaitGroup
}

// Start listens on a free port of 127.0.0.1.
func Start(options Options) (*Server, error) {
	if options.Mechanisms == "" {
		options.Mechanisms = "PLAIN LOGIN"
	}
	ca, config, err := certificates()
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := listener.Addr().(*net.TCPAddr)
	s := &Server{Host: "127.0.0.1", Port: addr.Port, CA: ca, options: options, listener: listener, tls: config}
	s.wg.Add(1)
	go s.serve()

	return s, nil
}

// Close stops listening and waits for open sessions to end.
func (s *Server) Close() {
	_ = s.listener.Close()
	s.wg.Wait()
}

// Refuse changes which recipients RCPT TO refuses, and with which code;
// nil takes everyone again.
func (s *Server) Refuse(codes map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.options.Refuse = codes
}

func (s *Server) currentOptions() Options {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.options
}

// Messages returns what was delivered so far.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]Message(nil), s.messages...)
}

func (s *Server) serve() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
			s.session(conn)
		}()
	}
}

type session struct {
	s       *Server
	conn    net.Conn
	r       *bufio.Reader
	secure  bool
	hello   string
	user    string
	from    string
	to      []string
	started bool
}

func (s *Server) session(conn net.Conn) {
	options := s.currentOptions()
	if options.Implicit {
		secure := tls.Server(conn, s.tls)
		if err := secure.Handshake(); err != nil {
			return
		}
		conn = secure
	}
	if options.Silent {
		_, _ = conn.Read(make([]byte, 1))
		return
	}
	ss := &session{s: s, conn: conn, r: bufio.NewReader(conn), secure: options.Implicit}
	ss.reply("220 smtpfake ESMTP")
	for {
		line, err := ss.line()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		if !ss.handle(strings.ToUpper(verb), arg) {
			return
		}
	}
}

// handle answers one command; false ends the session.
func (ss *session) handle(verb, arg string) bool {
	o := ss.s.currentOptions()
	switch verb {
	case "EHLO":
		ss.hello, ss.started = arg, true
		lines := []string{"250-smtpfake", "250-8BITMIME"}
		if o.StartTLS && !ss.secure {
			lines = append(lines, "250-STARTTLS")
		}
		if len(o.Users) > 0 {
			lines = append(lines, "250-AUTH "+o.Mechanisms)
		}
		lines = append(lines, "250 SIZE 10485760")
		ss.reply(strings.Join(lines, "\r\n"))
	case "HELO":
		ss.hello, ss.started = arg, true
		ss.reply("250 smtpfake")
	case "STARTTLS":
		if !o.StartTLS || ss.secure {
			ss.reply("502 5.5.1 not offered")
			return true
		}
		ss.reply("220 2.0.0 go ahead")
		secure := tls.Server(ss.conn, ss.s.tls)
		if err := secure.Handshake(); err != nil {
			return false
		}
		ss.conn, ss.r, ss.secure, ss.started = secure, bufio.NewReader(secure), true, false
	case "AUTH":
		ss.auth(arg)
	case "MAIL":
		switch {
		case !ss.started:
			ss.reply("503 5.5.1 EHLO first")
		case len(o.Users) > 0 && ss.user == "":
			ss.reply("530 5.7.0 authentication required")
		default:
			ss.from, ss.to = path(arg, "FROM:"), nil
			ss.reply("250 2.1.0 ok")
		}
	case "RCPT":
		to := path(arg, "TO:")
		if code, ok := o.Refuse[to]; ok {
			ss.reply(fmt.Sprintf("%d 5.1.1 <%s>: recipient refused", code, to))
			return true
		}
		ss.to = append(ss.to, to)
		ss.reply("250 2.1.5 ok")
	case "DATA":
		if ss.from == "" || len(ss.to) == 0 {
			ss.reply("503 5.5.1 MAIL and RCPT first")
			return true
		}
		ss.reply("354 end with <CRLF>.<CRLF>")
		data, err := ss.data()
		if err != nil {
			return false
		}
		ss.s.mu.Lock()
		ss.s.messages = append(ss.s.messages, Message{Hello: ss.hello, From: ss.from, To: ss.to, Data: data, TLS: ss.secure, User: ss.user})
		ss.s.mu.Unlock()
		ss.from, ss.to = "", nil
		ss.reply("250 2.0.0 queued")
	case "RSET":
		ss.from, ss.to = "", nil
		ss.reply("250 2.0.0 ok")
	case "NOOP":
		ss.reply("250 2.0.0 ok")
	case "QUIT":
		ss.reply("221 2.0.0 bye")
		return false
	default:
		ss.reply("502 5.5.2 unknown command")
	}

	return true
}

func (ss *session) auth(arg string) {
	o := ss.s.currentOptions()
	mechanism, initial, _ := strings.Cut(arg, " ")
	var user, pass string
	switch strings.ToUpper(mechanism) {
	case "PLAIN":
		if !strings.Contains(o.Mechanisms, "PLAIN") {
			ss.reply("504 5.5.4 not offered")
			return
		}
		if initial == "" {
			ss.reply("334 ")
			initial, _ = ss.line()
		}
		raw, _ := base64.StdEncoding.DecodeString(initial)
		parts := strings.Split(string(raw), "\x00")
		if len(parts) == 3 {
			user, pass = parts[1], parts[2]
		}
	case "LOGIN":
		if !strings.Contains(o.Mechanisms, "LOGIN") {
			ss.reply("504 5.5.4 not offered")
			return
		}
		ss.reply("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
		u, _ := ss.line()
		ss.reply("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
		p, _ := ss.line()
		ub, _ := base64.StdEncoding.DecodeString(u)
		pb, _ := base64.StdEncoding.DecodeString(p)
		user, pass = string(ub), string(pb)
	default:
		ss.reply("504 5.5.4 not offered")
		return
	}
	if want, ok := o.Users[user]; !ok || want != pass {
		ss.reply("535 5.7.8 authentication failed")
		return
	}
	ss.user = user
	ss.reply("235 2.7.0 ok")
}

// data reads the message up to the lone dot, undoing dot-stuffing.
func (ss *session) data() ([]byte, error) {
	var out bytes.Buffer
	for {
		line, err := ss.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if line == ".\r\n" {
			return out.Bytes(), nil
		}
		out.WriteString(strings.TrimPrefix(line, "."))
	}
}

func (ss *session) line() (string, error) {
	line, err := ss.r.ReadString('\n')

	return strings.TrimRight(line, "\r\n"), err
}

func (ss *session) reply(lines string) {
	_, _ = ss.conn.Write([]byte(lines + "\r\n"))
}

// path takes the address out of "FROM:<a@b> BODY=8BITMIME".
func path(arg, prefix string) string {
	arg = strings.TrimSpace(arg)
	if len(arg) >= len(prefix) && strings.EqualFold(arg[:len(prefix)], prefix) {
		arg = arg[len(prefix):]
	}
	address, _, _ := strings.Cut(strings.TrimSpace(arg), " ")

	return strings.Trim(address, "<>")
}

// certificates makes a CA and a certificate it signs for 127.0.0.1 and
// localhost.
func certificates() (*x509.CertPool, *tls.Config, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "smtpfake test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, nil, err
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}

	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	cert := tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}

	return pool, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, nil
}

// Addr is host:port.
func (s *Server) Addr() string {
	return net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
}
