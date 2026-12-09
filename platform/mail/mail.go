// Package mail tells a game server's owner of each report and block at
// the table by mail (docs/deployment.md#mail): one plain-text mail for
// each record the server's Config.Notify hears of, over SMTP with STARTTLS
// (port 587) or with TLS from the start (port 465). The settings are the
// JSON of the podman secret mounted at /run/secrets/mail; without it no
// mail goes, and the game log has the records all the same. It is no part
// of package server, which the apps' engine compiles.
package mail

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// settingsPath is where podman mounts the secret (Secret=…,target=mail).
const settingsPath = "/run/secrets/mail"

// Mailer sends the mails of one game's server. Its zero value is not
// ready: use New.
type Mailer struct {
	game    string
	path    string
	log     *slog.Logger
	timeout time.Duration                     // the whole of one mail, from the dial to QUIT
	perHour int                               // mails at most in any hour; more are held back
	perIP   int                               // of those at most for one address of the person who blocked or reported
	tlsPort int                               // the port of TLS from the start (465), else STARTTLS
	roots   *x509.CertPool                    // nil: the system's; tests trust their own
	now     func() time.Time                  // tests
	read    func(name string) ([]byte, error) // os.ReadFile; tests make it fail

	mu      sync.Mutex
	mtime   time.Time // of the settings as read
	size    int64
	set     *settings       // nil: none that can be used
	said    string          // what the log last said of the settings
	sent    []sent          // the mails of the last hour
	holding bool            // the log said that mails are held back
	heldIPs map[string]bool // the addresses whose mails the log said are held back
}

// sent is a mail sent: when, and for whose address.
type sent struct {
	at time.Time
	ip string
}

// settings are the secret's JSON. Port 0 is 587.
type settings struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
	Pass string `json:"pass"`
	From string `json:"from"`
	To   string `json:"to"`
}

// New is the mailer of game's server, logging to log. It does nothing
// until the first Notify.
func New(game string, log *slog.Logger) *Mailer {
	return &Mailer{game: game, path: settingsPath, log: log, timeout: 10 * time.Second, perHour: 30, perIP: 5, tlsPort: 465,
		now: time.Now, read: os.ReadFile, heldIPs: map[string]bool{}}
}

// Notify mails the owner of record, the game log's record of kind
// "report" or "block". It is the server's Config.Notify, called on a
// goroutine of its own, and takes at most the mailer's timeout (10 s).
// Without settings, past 30 mails in an hour, or past 5 of them for the
// address of the person who blocked or reported, so that one address
// cannot use up the others' mails, it sends nothing and says so once in
// the log.
func (m *Mailer) Notify(kind string, record any) {
	raw, r, err := decode(record)
	if err != nil {
		m.log.Error("mail failed", "kind", kind, "err", err.Error())
		return
	}
	s := m.take(r.By.IP)
	if s == nil {
		return
	}
	if err := m.send(s, message(s, m.game, kind, raw, r, m.now())); err != nil {
		m.log.Error("mail failed", "kind", kind, "err", err.Error())
		return
	}
	m.log.Info("mail sent", "kind", kind)
}

// take is the settings for one more mail for address ip, or nil: no
// settings, or the hour's mails sent, of all or of ip.
func (m *Mailer) take(ip string) *settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.settings()
	if s == nil {
		return nil
	}
	now := m.now()
	k := 0
	for k < len(m.sent) && now.Sub(m.sent[k].at) >= time.Hour {
		k++
	}
	m.sent = m.sent[k:]
	per := map[string]int{}
	for _, x := range m.sent {
		per[x.ip]++
	}
	for held := range m.heldIPs {
		if per[held] < m.perIP {
			delete(m.heldIPs, held)
		}
	}
	switch {
	case len(m.sent) >= m.perHour:
		if !m.holding {
			m.log.Warn("mail held back: the reports and blocks are in the game log", "per_hour", m.perHour)
		}
		m.holding = true
		return nil
	case per[ip] >= m.perIP:
		if !m.heldIPs[ip] {
			m.log.Warn("mail held back for an address: its reports and blocks are in the game log", "ip", ip, "per_hour", m.perIP)
		}
		m.heldIPs[ip] = true
		return nil
	}
	m.holding = false
	m.sent = append(m.sent, sent{now, ip})
	return s
}

// settings reads the settings file when it changed since it was read;
// m.mu must be held. The log hears of no file once, and of a file it
// cannot use once each time it changes, never with the password.
func (m *Mailer) settings() *settings {
	fi, err := os.Stat(m.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		m.set, m.mtime, m.size = nil, time.Time{}, 0
		m.say("none", slog.LevelInfo, "mail: no settings, so no mail; reports and blocks are in the game log", "file", m.path)
		return nil
	case err != nil:
		m.say("unreadable", slog.LevelError, "mail: cannot read the settings", "err", err.Error())
		return nil
	case fi.ModTime().Equal(m.mtime) && fi.Size() == m.size:
		return m.set
	}
	data, err := m.read(m.path)
	if err != nil {
		// Read again at the next mail, as the time and size are not kept.
		m.set = nil
		m.say("unreadable", slog.LevelError, "mail: cannot read the settings", "err", err.Error())
		return nil
	}
	m.mtime, m.size, m.set, m.said = fi.ModTime(), fi.Size(), nil, ""
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		// The error may quote the file: only that it is no such JSON.
		m.say("bad", slog.LevelError, "mail: the settings are not JSON with host, port, user, pass, from and to", "file", m.path)
		return nil
	}
	if s.Port == 0 {
		s.Port = 587
	}
	if why := s.check(); why != "" {
		m.say("bad", slog.LevelError, "mail: the settings cannot be used", "why", why)
		return nil
	}
	m.set = &s
	m.say("ok", slog.LevelInfo, "mail: settings read", "host", s.Host, "port", s.Port, "to", s.To)
	return m.set
}

// check says what makes s unusable, "" for nothing.
func (s *settings) check() string {
	switch {
	case s.Host == "" || strings.ContainsAny(s.Host, " \r\n"):
		return "no host"
	case s.Port < 1 || s.Port > 65535:
		return "port " + strconv.Itoa(s.Port)
	case s.User == "" || s.Pass == "":
		return "no user or pass"
	}
	for _, a := range []string{s.From, s.To} {
		if _, err := netmail.ParseAddress(a); err != nil {
			return "from or to is no address"
		}
	}
	return ""
}

// say logs msg when the log said something else of the settings last.
func (m *Mailer) say(what string, level slog.Level, msg string, args ...any) {
	if m.said == what {
		return
	}
	m.said = what
	m.log.Log(context.Background(), level, msg, args...)
}

// send sends msg as s says, all within the mailer's timeout. The password
// goes over TLS only: STARTTLS, unless the port is one of TLS from the
// start, and a server without it gets nothing.
func (m *Mailer) send(s *settings, msg []byte) error {
	deadline := time.Now().Add(m.timeout)
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	tc := &tls.Config{ServerName: s.Host, RootCAs: m.roots, MinVersion: tls.VersionTLS12}
	d := &net.Dialer{Deadline: deadline}
	var conn net.Conn
	var err error
	if s.Port == m.tlsPort {
		conn, err = tls.DialWithDialer(d, "tcp", addr, tc)
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	defer c.Close()
	if s.Port != m.tlsPort {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the server offers no STARTTLS")
		}
		if err := c.StartTLS(tc); err != nil {
			return err
		}
	}
	from, _ := netmail.ParseAddress(s.From)
	to, _ := netmail.ParseAddress(s.To)
	if err := c.Auth(smtp.PlainAuth("", s.User, s.Pass, s.Host)); err != nil {
		return err
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// person and record are what a mail reads of the game log's records of
// a report and a block (docs/server.md#game-log).
type person struct {
	Seat   int    `json:"seat"`
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Device string `json:"device"`
	Key    string `json:"key"`
}

type record struct {
	T      string    `json:"t"`
	Match  string    `json:"match"`
	At     time.Time `json:"at"`
	Room   string    `json:"room"`
	Reason string    `json:"reason"`
	Text   string    `json:"text"`
	Left   bool      `json:"left"`
	By     person    `json:"by"`
	Of     person    `json:"of"`
	Lines  []struct {
		At   time.Time `json:"at"`
		Text string    `json:"text"`
	} `json:"lines"`
}

// decode is the JSON of rec, a record of the game log, indented, and what
// a mail reads of it.
func decode(rec any) ([]byte, record, error) {
	var r record
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err == nil {
		err = json.Unmarshal(raw, &r)
	}
	return raw, r, err
}

// message is the mail of r, decoded from raw, a record of kind, "report" or
// "block", of game, written at now: the headers, and as its body the
// record in Dutch lines followed by its JSON, quoted-printable.
func message(s *settings, game, kind string, raw []byte, r record, now time.Time) []byte {
	var body strings.Builder
	where := "in de lobby"
	if r.Match != "" {
		where = "in partij " + r.Match
	}
	subject := fmt.Sprintf("Blokkade: %s aan tafel %s (%s)", r.Of.Name, r.Room, game)
	if kind == "report" {
		subject = fmt.Sprintf("Melding: %s aan tafel %s (%s)", r.Of.Name, r.Room, game)
		fmt.Fprintf(&body, "%s meldde %s aan tafel %s van %s, %s.\n", r.By.Name, r.Of.Name, r.Room, game, where)
		fmt.Fprintf(&body, "Reden: %s\n", r.Reason)
		if r.Text != "" {
			fmt.Fprintf(&body, "Toelichting: %s\n", r.Text)
		}
	} else {
		fmt.Fprintf(&body, "%s blokkeerde %s aan tafel %s van %s, %s.\n", r.By.Name, r.Of.Name, r.Room, game, where)
	}
	fmt.Fprintf(&body, "Tijd: %s\n\n", r.At.UTC().Format("2006-01-02 15:04:05 MST"))
	left := ""
	if r.Left {
		left = ", al vertrokken"
	}
	label := "Geblokkeerd"
	if kind == "report" {
		label = "Gemeld"
	}
	writePerson(&body, label, r.Of, left)
	writePerson(&body, "Door", r.By, "")
	if kind == "report" {
		if len(r.Lines) == 0 {
			fmt.Fprintf(&body, "\n%s typte niets aan deze tafel.\n", r.Of.Name)
		} else {
			fmt.Fprintf(&body, "\nDe laatste regels van %s:\n", r.Of.Name)
			for _, l := range r.Lines {
				fmt.Fprintf(&body, "  %s  %s\n", l.At.UTC().Format("15:04:05"), l.Text)
			}
		}
	}
	// The line of the ban file that keeps them away (docs/deployment.md#the-ban-file).
	switch {
	case r.Of.Key != "":
		fmt.Fprintf(&body, "\nWeren: de regel key:%s in bans.txt van het volume %s-games.\n", r.Of.Key, game)
	case r.Of.IP != "":
		fmt.Fprintf(&body, "\nWeren: de regel %s in bans.txt van het volume %s-games (geen sleutel; een adres delen soms velen).\n", r.Of.IP, game)
	}
	fmt.Fprintf(&body, "\nHet record:\n%s\n", raw)

	var b bytes.Buffer
	id := make([]byte, 12)
	crand.Read(id)
	domain := "localhost"
	if a, err := netmail.ParseAddress(s.From); err == nil {
		if _, d, ok := strings.Cut(a.Address, "@"); ok {
			domain = d
		}
	}
	for _, h := range [][2]string{
		{"From", s.From},
		{"To", s.To},
		{"Subject", mime.QEncoding.Encode("utf-8", oneLine(subject))},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	qp.Write([]byte(strings.ReplaceAll(body.String(), "\n", "\r\n")))
	qp.Close()
	return b.Bytes()
}

// writePerson writes a person of a record: a line with the name and seat,
// and one with what tells them apart.
func writePerson(b *strings.Builder, label string, p person, extra string) {
	fmt.Fprintf(b, "%s: %s (plaats %d)%s\n", label, p.Name, p.Seat, extra)
	fmt.Fprintf(b, "  adres %s, sleutel %s\n  apparaat %s\n", dash(p.IP), dash(p.Key), dash(p.Device))
}

// dash is s, or a dash for nothing.
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// oneLine is s without line breaks, for a header.
func oneLine(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }
