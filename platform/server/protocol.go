package server

import (
	"encoding/json"

	"jannie/platform/cards"
)

// inMsg is any client message; the fields used depend on T
// (docs/protocol.md#client--server). A game reads its own fields from
// raw (Msg).
type inMsg struct {
	T     string          `json:"t"`
	Name  string          `json:"name"`
	Opts  json.RawMessage `json:"opts"`
	Start bool            `json:"start"`
	Code  string          `json:"code"`
	Token string          `json:"token"`
	Seat  *int            `json:"seat"`
	ID    string          `json:"id"` // bot: the persona; call: the call session ("" hangs up)
	Text  string          `json:"text"`
	AI    *bool           `json:"ai"`
	Left  *bool           `json:"left"` // vote, optional: the question it answers is about a seat its player left
	Mic   *bool           `json:"mic"`  // call: the microphone is on
	Cam   *bool           `json:"cam"`  // call: the camera is on
	To    string          `json:"to"`   // rtc: the call session it is for
	Desc  *rtcDesc        `json:"desc"` // rtc: the session description (call.go)
	Key   string          `json:"key"`  // create, join: the device's key (block.go)
	On    *bool           `json:"on"`   // block: on, or the block lifted
	TS    int64           `json:"ts"`   // block, report: the ts of the chat line tapped, 0 for none (block.go)
	// report: the code of its reason (report.go)
	Reason string `json:"reason"`

	raw json.RawMessage // the message as it came in: the game reads its own fields (Msg)
}

// Error codes on the wire.
const (
	errUnknown    = "onbekend"
	errFull       = "vol"
	errStarted    = "gestart"
	errNotHost    = "geen-host"
	errNotTurn    = "niet-jouw-beurt"
	errInvalid    = "ongeldig"
	errLimit      = "limiet"
	errTooMany    = "te-veel-spellen"
	errRestarting = "herstart"
	errAppOld     = "app-oud"
	errName       = "naam"
	errBanned     = "geweerd"
)

type errorMsg struct {
	T    string `json:"t"`
	Code string `json:"code"`
	Msg  string `json:"msg"`
	For  string `json:"for,omitempty"` // the refused message's type, for a block or a report
}

type joinedMsg struct {
	T     string `json:"t"`
	Code  string `json:"code"`
	Seat  int    `json:"seat"`
	Token string `json:"token"`
}

type updateMsg struct {
	T   string `json:"t"`
	Seq int    `json:"seq"`
	Ev  any    `json:"ev"`
	S   any    `json:"s"` // the game's Play.State
}

type chatMsg struct {
	Seat int    `json:"seat"`
	Name string `json:"name"`
	Text string `json:"text"`
	TS   int64  `json:"ts"`
	Bot  bool   `json:"bot"`
	Sys  bool   `json:"sys"`
	// Coach: a line of the game's coach that the coach bubble shows, not a
	// speech bubble (Table.CoachChat: klaverjas's Juf Jannie in training, a
	// lesson step or the explanation of a trick).
	Coach bool `json:"coach,omitempty"`

	from *party // the person who typed it, never sent; nil for the table's and the bots' lines (block.go)
}

type chatOut struct {
	T   string  `json:"t"`
	Msg chatMsg `json:"msg"`
}

type chatlogMsg struct {
	T    string    `json:"t"`
	Msgs []chatMsg `json:"msgs"`
}

// refusedMsg tells the host that name could not join: the table is full.
type refusedMsg struct {
	T    string `json:"t"`
	Name string `json:"name"`
}

// reportedMsg tells a reporter that the report is taken (report.go).
type reportedMsg struct {
	T string `json:"t"` // "reported"
}

// rtcOut passes a session description on from one call session to
// another (call.go).
type rtcOut struct {
	T    string   `json:"t"` // "rtc"
	From string   `json:"from"`
	Seat int      `json:"seat"`
	Desc *rtcDesc `json:"desc"`
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("server: marshal: " + err.Error())
	}
	return b
}

func errorJSON(code, msg string) []byte {
	return mustJSON(errorMsg{T: "error", Code: code, Msg: msg})
}

// pongMsg answers a ping with the server's version: a page that sees it
// change knows another server took over (docs/frontend.md#connection).
type pongMsg struct {
	T string `json:"t"`
	V string `json:"v"`
}

// Events (ev.type), one struct per kind so zero values are always written.

type evLobby struct {
	Type string `json:"type"`
}

type evGameOver struct {
	Type   string `json:"type"`
	Total  []int  `json:"total"`
	Winner int    `json:"winner"`
}

// evSeat is join, leave, away, back and takeover, and with three players
// discard.
type evSeat struct {
	Type string     `json:"type"`
	Seat cards.Seat `json:"seat"`
}

type rosterEntry struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
	Color string `json:"color"`
	Bio   string `json:"bio"`
}

type playerState struct {
	Name      string     `json:"name"`
	Bot       bool       `json:"bot"`
	BotID     string     `json:"botId"`
	Emoji     string     `json:"emoji"`
	Color     string     `json:"color"`
	Connected bool       `json:"connected"`
	Away      bool       `json:"away"`
	Left      bool       `json:"left"`
	Vote      *bool      `json:"vote"`
	Call      *callState `json:"call"`
	Cards     int        `json:"cards"`
	Ready     bool       `json:"ready"`
	Blocked   bool       `json:"blocked,omitempty"` // for this viewer only: they blocked this player (block.go)
	App       bool       `json:"app,omitempty"`     // the connection that holds the seat is an app's (client.app)
}

// takeoverState is the question to the table: may an AI play the seat the
// game waits for? Left: its player left (else they dropped out).
type takeoverState struct {
	Seat cards.Seat `json:"seat"`
	Left bool       `json:"left"`
}
