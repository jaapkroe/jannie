package mail

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP is an SMTP server on 127.0.0.1 that speaks enough of the
// protocol for the mailer: STARTTLS (when offered) or TLS from the start
// with a certificate of its own, AUTH PLAIN, MAIL, RCPT and DATA. It hands
// each mail it takes to got.
type fakeSMTP struct {
	ln       net.Listener
	tls      *tls.Config
	roots    *x509.CertPool
	starttls bool // offers STARTTLS
	implicit bool // TLS from the start
	got      chan fakeMail
}

// fakeMail is what the fake server took of a mail: the AUTH PLAIN
// credentials, the envelope, the data, and whether it came over TLS.
type fakeMail struct {
	user, pass, from, to, data string
	tls                        bool
}

// newFakeSMTP starts a fake server with a fresh self-signed certificate
// for 127.0.0.1; it stops with the test.
func newFakeSMTP(t *testing.T, starttls, implicit bool) *fakeSMTP {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln, roots: roots, starttls: starttls, implicit: implicit, got: make(chan fakeMail, 8),
		tls: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

// serve speaks SMTP on one connection.
func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	var m fakeMail
	if f.implicit {
		tc := tls.Server(c, f.tls)
		if tc.Handshake() != nil {
			return
		}
		c, m.tls = tc, true
	}
	r := bufio.NewReader(c)
	say := func(s string) { io.WriteString(c, s+"\r\n") }
	say("220 fake")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		switch verb := strings.ToUpper(strings.SplitN(cmd, " ", 2)[0]); verb {
		case "EHLO":
			if f.starttls && !m.tls {
				say("250-fake\r\n250-STARTTLS\r\n250 AUTH PLAIN")
			} else {
				say("250-fake\r\n250 AUTH PLAIN")
			}
		case "STARTTLS":
			say("220 go ahead")
			tc := tls.Server(c, f.tls)
			if tc.Handshake() != nil {
				return
			}
			c, m.tls, r = tc, true, bufio.NewReader(tc)
		case "AUTH":
			b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(cmd, "AUTH PLAIN "))
			parts := strings.Split(string(b), "\x00")
			if len(parts) == 3 {
				m.user, m.pass = parts[1], parts[2]
			}
			say("235 ok")
		case "MAIL":
			m.from = cmd
			say("250 ok")
		case "RCPT":
			m.to = cmd
			say("250 ok")
		case "DATA":
			say("354 go ahead")
			var data strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(l)
			}
			m.data = data.String()
			f.got <- m
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// logBuf is a log a test can read.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logBuf) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// mailer is a Mailer of toepen with its settings file in a fresh
// directory (written when s is not nil), trusting f's certificate, and
// its log.
func mailer(t *testing.T, f *fakeSMTP, s *settings) (*Mailer, *logBuf) {
	t.Helper()
	lb := &logBuf{}
	m := New("toepen", slog.New(slog.NewTextHandler(lb, nil)))
	m.path = filepath.Join(t.TempDir(), "mail")
	if f != nil {
		m.roots = f.roots
	}
	if s != nil {
		writeSettings(t, m.path, *s, time.Now().Add(-time.Hour))
	}
	return m, lb
}

// writeSettings writes the settings file at path with its time set to at.
func writeSettings(t *testing.T, path string, s settings, at time.Time) {
	t.Helper()
	b, _ := json.Marshal(s)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(path, at, at)
}

// settingsFor are settings for the fake server f.
func settingsFor(f *fakeSMTP) *settings {
	return &settings{Host: "127.0.0.1", Port: f.port(), User: "server@example.org", Pass: "token-geheim-123",
		From: "Jannie <server@example.org>", To: "eigenaar@example.org"}
}

// report is a report record as the game log has it.
var report = json.RawMessage(`{"t":"report","match":"","at":"2026-12-09T10:13:38Z","room":"ABCD","reason":"grof",
	"text":"scheldt steeds","by":{"seat":0,"name":"Anna","ip":"192.0.2.1","device":"Firefox","key":"0123456789abcdef0123456789abcdef"},
	"of":{"seat":2,"name":"Brâm","ip":"192.0.2.2","device":"Safari","key":"fedcba9876543210fedcba9876543210"},"left":true,
	"lines":[{"at":"2026-12-09T10:12:01Z","text":"eerste regel"},{"at":"2026-12-09T10:12:30Z","text":"tweede regel"}]}`)

// decoded is a mail's subject and body.
func decoded(t *testing.T, data string) (subject, body string, header mail.Header) {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	subject, err = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil {
		t.Fatal(err)
	}
	return subject, string(b), msg.Header
}

// TestMail: a report goes as one mail over STARTTLS, authenticated with
// the settings' user and pass, from and to their addresses, with the
// subject Q-encoded and a body of Dutch lines (the reason, the text, both
// people, the last lines, the ban line) and the record's JSON; the log
// never has the password. TLS from the start works the same. A fake
// server on 127.0.0.1; milliseconds.
func TestMail(t *testing.T) {
	t.Parallel()
	for _, implicit := range []bool{false, true} {
		f := newFakeSMTP(t, !implicit, implicit)
		m, lb := mailer(t, f, settingsFor(f))
		if implicit {
			m.tlsPort = f.port()
		}
		m.Notify("report", report)
		var got fakeMail
		select {
		case got = <-f.got:
		default:
			t.Fatalf("no mail (implicit TLS %v); log:\n%s", implicit, lb)
		}
		if !got.tls || got.user != "server@example.org" || got.pass != "token-geheim-123" ||
			got.from != "MAIL FROM:<server@example.org>" || got.to != "RCPT TO:<eigenaar@example.org>" {
			t.Errorf("implicit TLS %v: %+v", implicit, got)
		}
		subject, body, h := decoded(t, got.data)
		if subject != "Melding: Brâm aan tafel ABCD (toepen)" || h.Get("From") != "Jannie <server@example.org>" ||
			h.Get("To") != "eigenaar@example.org" || !strings.HasSuffix(h.Get("Message-ID"), "@example.org>") {
			t.Errorf("subject %q, headers %v", subject, h)
		}
		for _, want := range []string{
			"Anna meldde Brâm aan tafel ABCD van toepen, in de lobby.\r\n", "Reden: grof\r\n", "Toelichting: scheldt steeds\r\n",
			"Tijd: 2026-12-09 10:13:38 UTC\r\n", "Gemeld: Brâm (plaats 2), al vertrokken\r\n", "adres 192.0.2.2, sleutel fedcba9876543210fedcba9876543210\r\n",
			"Door: Anna (plaats 0)\r\n", "  10:12:01  eerste regel\r\n  10:12:30  tweede regel\r\n",
			"key:fedcba9876543210fedcba9876543210 in bans.txt van het volume toepen-games", `"reason": "grof"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("implicit TLS %v: the body has no %q:\n%s", implicit, want, body)
			}
		}
		if strings.Contains(lb.String(), "geheim") || !strings.Contains(lb.String(), "mail sent") {
			t.Errorf("log:\n%s", lb)
		}
	}
}

// TestMailBlock: a block's mail names it so, with who was blocked and
// by whom, in the match. A fake server on 127.0.0.1; milliseconds.
func TestMailBlock(t *testing.T) {
	t.Parallel()
	f := newFakeSMTP(t, true, false)
	m, _ := mailer(t, f, settingsFor(f))
	m.Notify("block", json.RawMessage(`{"t":"block","match":"9f1b","at":"2026-12-09T10:13:38Z","room":"ABCD","on":true,
		"by":{"seat":0,"name":"Anna","ip":"192.0.2.1"},"of":{"seat":1,"name":"Bram","ip":"192.0.2.2"}}`))
	subject, body, _ := decoded(t, (<-f.got).data)
	if subject != "Blokkade: Bram aan tafel ABCD (toepen)" || !strings.Contains(body, "Anna blokkeerde Bram aan tafel ABCD van toepen, in partij 9f1b.") ||
		!strings.Contains(body, "Geblokkeerd: Bram (plaats 1)\r\n") || !strings.Contains(body, "Weren: de regel 192.0.2.2 in bans.txt") ||
		strings.Contains(body, "laatste regels") {
		t.Errorf("%q:\n%s", subject, body)
	}
}

// TestMailNoTLS: a server without STARTTLS gets no password and no mail;
// the log says the mail failed, without the password. A fake server on
// 127.0.0.1; milliseconds.
func TestMailNoTLS(t *testing.T) {
	t.Parallel()
	f := newFakeSMTP(t, false, false)
	m, lb := mailer(t, f, settingsFor(f))
	m.Notify("report", report)
	select {
	case got := <-f.got:
		t.Fatalf("a mail without TLS: %+v", got)
	default:
	}
	if l := lb.String(); !strings.Contains(l, "mail failed") || !strings.Contains(l, "STARTTLS") || strings.Contains(l, "geheim") {
		t.Errorf("log:\n%s", l)
	}
}

// TestMailTimeout: a server that never answers holds a mail no longer
// than the timeout (here 200 ms; the test allows 5 s). A listener on
// 127.0.0.1; 200 ms.
func TestMailTimeout(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // silent until the test ends
		}
	}()
	s := &settings{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "u", Pass: "p", From: "a@example.org", To: "b@example.org"}
	m, lb := mailer(t, nil, s)
	m.timeout = 200 * time.Millisecond
	done := make(chan struct{})
	go func() { m.Notify("report", report); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still sending after 5 s")
	}
	if !strings.Contains(lb.String(), "mail failed") {
		t.Errorf("log:\n%s", lb)
	}
}

// TestMailSettings: without a settings file nothing is sent and the log
// says so once; a file that appears is read, one that changes read again,
// and unusable settings are said once, never with the password. A fake
// server on 127.0.0.1; milliseconds.
func TestMailSettings(t *testing.T) {
	t.Parallel()
	f := newFakeSMTP(t, true, false)
	m, lb := mailer(t, f, nil)
	m.Notify("report", report)
	m.Notify("report", report)
	if n := strings.Count(lb.String(), "no settings"); n != 1 {
		t.Errorf("said %d times:\n%s", n, lb)
	}
	s := settingsFor(f)
	t0 := time.Now().Add(-time.Hour)
	writeSettings(t, m.path, *s, t0)
	m.Notify("report", report)
	<-f.got
	bad := *s
	bad.To = "geen adres"
	writeSettings(t, m.path, bad, t0.Add(time.Minute))
	m.Notify("report", report)
	m.Notify("report", report)
	os.WriteFile(m.path, []byte(`{"pass": "geheim-en-kapot`), 0o600)
	os.Chtimes(m.path, t0.Add(2*time.Minute), t0.Add(2*time.Minute))
	m.Notify("report", report)
	select {
	case got := <-f.got:
		t.Errorf("mailed with unusable settings: %+v", got)
	default:
	}
	l := lb.String()
	if strings.Count(l, "cannot be used") != 1 || strings.Count(l, "not JSON") != 1 || strings.Contains(l, "geheim") {
		t.Errorf("log:\n%s", l)
	}
}

// TestMailCap: past the mails of an hour (here 2) a mail is held back and
// the log says so once; an hour later mails go again. A fake server on
// 127.0.0.1 and a clock of the test's; milliseconds.
func TestMailCap(t *testing.T) {
	t.Parallel()
	f := newFakeSMTP(t, true, false)
	m, lb := mailer(t, f, settingsFor(f))
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.perHour = 2
	for range 4 {
		m.Notify("report", report)
	}
	if n := len(f.got); n != 2 {
		t.Errorf("%d mails", n)
	}
	if n := strings.Count(lb.String(), "held back"); n != 1 {
		t.Errorf("said %d times:\n%s", n, lb)
	}
	now = now.Add(time.Hour)
	m.Notify("report", report)
	if n := len(f.got); n != 3 {
		t.Errorf("%d mails an hour later", n)
	}
}

// reportFrom is a report record by a reporter at address ip.
func reportFrom(ip string) json.RawMessage {
	return json.RawMessage(strings.Replace(string(report), `"ip":"192.0.2.1"`, `"ip":"`+ip+`"`, 1))
}

// TestMailCapIP: past the mails of an hour for one address (5) that
// address's reports and blocks are held back, and the log says so once,
// while another address's still go; an hour later the address's mails go
// again. A fake server on 127.0.0.1 and a clock of the test's;
// milliseconds.
func TestMailCapIP(t *testing.T) {
	t.Parallel()
	f := newFakeSMTP(t, true, false)
	m, lb := mailer(t, f, settingsFor(f))
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	for range 7 {
		m.Notify("report", reportFrom("198.51.100.7"))
	}
	m.Notify("block", reportFrom("198.51.100.7"))
	if n := len(f.got); n != 5 {
		t.Errorf("%d mails for one address", n)
	}
	m.Notify("report", reportFrom("203.0.113.9"))
	if n := len(f.got); n != 6 {
		t.Errorf("%d mails with another address", n)
	}
	if l := lb.String(); strings.Count(l, "held back for an address") != 1 || !strings.Contains(l, "198.51.100.7") {
		t.Errorf("log:\n%s", l)
	}
	now = now.Add(time.Hour)
	m.Notify("report", reportFrom("198.51.100.7"))
	if n := len(f.got); n != 7 {
		t.Errorf("%d mails an hour later", n)
	}
}

// TestMailReadFails: settings that cannot be read are read again at the
// next mail, also when the file did not change. A fake server on
// 127.0.0.1; milliseconds.
func TestMailReadFails(t *testing.T) {
	t.Parallel()
	f := newFakeSMTP(t, true, false)
	m, lb := mailer(t, f, settingsFor(f))
	m.read = func(string) ([]byte, error) { return nil, os.ErrPermission }
	m.Notify("report", report)
	if n := len(f.got); n != 0 || !strings.Contains(lb.String(), "cannot read the settings") {
		t.Errorf("%d mails; log:\n%s", n, lb)
	}
	m.read = os.ReadFile
	m.Notify("report", report)
	if n := len(f.got); n != 1 {
		t.Errorf("%d mails once the file reads; log:\n%s", n, lb)
	}
}
