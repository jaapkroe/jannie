package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Notifications (docs/admin.md#notifications): the owner hears of every
// new report and of every ban the rule makes through their own ntfy
// server, with the settings of two podman secrets.

// secretsDir is where podman mounts the secrets (Secret=…,target=ntfy-url
// and target=ntfy-token).
const secretsDir = "/run/secrets"

// notice is one notification: its title, text and ntfy's tags.
type notice struct {
	title, body, tags string
}

// ntfy sends the notices to a topic of an ntfy server, one at a time, in
// the order they come.
type ntfy struct {
	url, token string
	client     *http.Client
	queue      chan notice
	log        *slog.Logger
}

// loadNtfy reads the settings in dir, each file trimmed of white space:
// ntfy-url, the topic's address (https://…/<topic>), and ntfy-token, an
// access token, which may be left out; nil, and no error, without
// ntfy-url. No error names what the files hold.
func loadNtfy(dir string, log *slog.Logger) (*ntfy, error) {
	u, err := os.ReadFile(filepath.Join(dir, "ntfy-url"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tok, err := os.ReadFile(filepath.Join(dir, "ntfy-token"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	n := &ntfy{url: strings.TrimSpace(string(u)), token: strings.TrimSpace(string(tok)),
		client: &http.Client{Timeout: 10 * time.Second}, queue: make(chan notice, 100), log: log}
	if !httpsURL(n.url) {
		return nil, errors.New("ntfy-url is no https address")
	}
	if strings.ContainsFunc(n.token, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return nil, errors.New("ntfy-token holds a space or a control character")
	}
	return n, nil
}

// httpsURL reports whether s is an https address: the topic's name and the
// token are its secrets, so they go over TLS only.
func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// run sends what tell queued, until the admin stops.
func (n *ntfy) run() {
	for m := range n.queue {
		if err := n.send(m); err != nil {
			n.log.Warn("ntfy: a notification failed", "err", err.Error())
		}
	}
}

// tell queues m; past 100 waiting it drops m, and says so.
func (n *ntfy) tell(m notice) {
	select {
	case n.queue <- m:
	default:
		n.log.Warn("ntfy: too many notifications waiting, one dropped")
	}
}

// send posts m to the topic: its text as the body, its title and tags as
// headers, the token as a bearer token.
func (n *ntfy) send(m notice) error {
	req, err := http.NewRequest(http.MethodPost, n.url, strings.NewReader(m.body))
	if err != nil {
		return errors.New("the url cannot be used")
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("Title", m.title)
	req.Header.Set("Tags", m.tags)
	if n.token != "" {
		req.Header.Set("Authorization", "Bearer "+n.token)
	}
	resp, err := n.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the url, which holds the topic
		}
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

// The texts of the notices, in Dutch.

// reasons are the words of a report's reason codes, as the page has them
// (docs/protocol.md#client--server).
var reasons = map[string]string{"grof": "grof of beledigend", "seksueel": "seksueel of naakt",
	"bedreigend": "bedreigend of pesten", "anders": "iets anders"}

// reportNotice tells of report r of game, and what the rule made of it.
func reportNotice(game string, r record, v verdict) notice {
	m := notice{title: "Melding bij " + gameTitle(game), tags: "warning"}
	reason := reasons[r.Reason]
	if reason == "" {
		reason = r.Reason
	}
	lines := []string{nameOf(r.By) + " meldde " + nameOf(r.Of) + ": " + reason + "."}
	if t := strings.TrimSpace(r.Text); t != "" {
		lines = append(lines, "“"+cut(t, 140)+"”")
	}
	lines = append(lines, outcome(r, v))
	if v.Banned != nil {
		m.title, m.tags = "Geweerd bij "+gameTitle(game), "no_entry"
	}
	m.body = strings.Join(lines, "\n")
	return m
}

// floodNotice tells of the ban of reporter by, for too many reports.
func floodNotice(game string, by *player) notice {
	return notice{title: "Geweerd bij " + gameTitle(game), body: nameOf(by) + " is geweerd: meer dan 10 meldingen op een dag.", tags: "no_entry"}
}

// outcome is what the rule made of report r, in a sentence.
func outcome(r record, v verdict) string {
	switch {
	case v.Banned != nil:
		return nameOf(r.Of) + " is geweerd, gemeld door " + and(v.Banned) + "."
	case v.Why == "already":
		return nameOf(r.Of) + " was al geweerd."
	case v.Why != "":
		return whyNot(r, v)
	}
	return "Nog niet geweerd: " + melders(v.Reporters, v.Waiting) + "."
}

// melders says n reporters of open reports, of whom waiting wait, as
// docs/admin.md#the-ban-rule has it: "2 melders, van wie 1 de afgelopen 24
// uur al iemand liet weren".
func melders(n, waiting int) string {
	s := fmt.Sprintf("%d melders", n)
	if n == 1 {
		s = "één melder"
	}
	verb := "liet"
	if waiting > 1 {
		verb = "lieten"
	}
	switch {
	case waiting == 0:
		return s
	case waiting == n:
		return s + ", die de afgelopen 24 uur al iemand " + verb + " weren"
	}
	return fmt.Sprintf("%s, van wie %d de afgelopen 24 uur al iemand %s weren", s, waiting, verb)
}

// whyNot says why report r did not count toward a ban, "" when it did.
func whyNot(r record, v verdict) string {
	switch v.Why {
	case "nokey":
		return "Niet te weren: " + nameOf(r.Of) + " heeft geen sleutel (een oude app)."
	case "anon":
		return "Telt niet mee: de melder heeft geen sleutel (een oude app)."
	case "self":
		return "Telt niet mee: melder en gemelde hebben dezelfde sleutel."
	case "banned":
		return "Telt niet mee: " + nameOf(r.By) + " is geweerd."
	case "already":
		return "Telt niet mee: " + nameOf(r.Of) + " was al geweerd."
	}
	return ""
}

// gameTitle is a game's name with a capital: "Klaverjas".
func gameTitle(game string) string { return strings.ToUpper(game[:1]) + game[1:] }

// nameOf is a person's name in a notice, "iemand" for none.
func nameOf(p *player) string {
	if p == nil || strings.TrimSpace(p.Name) == "" {
		return "iemand"
	}
	return p.Name
}

// cut is s cut to n characters, with an ellipsis when it was longer.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
