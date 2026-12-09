package main

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// The ban rule (docs/admin.md#the-ban-rule): a person reported by two
// different reporters is banned, by the device key; a reporter who helped
// ban someone does not count again for a day; a reporter with more than
// ten reports in a day is banned themself. The rule reads a game's report
// records and its ban file only, in the order of time, so it decides the
// same every time, after a restart too.

const (
	banReporters = 2              // the different reporters that ban a person
	floodReports = 10             // the reports in a day a reporter may file; one more bans them
	ruleDay      = 24 * time.Hour // the rule's day, rolling
)

// verdict is what the rule made of a report when it came.
type verdict struct {
	Counts    bool     // it counted toward a ban of the person reported
	Why       string   // why it did not: a code of whyNot
	Banned    []string // it banned the person reported: the reporters' names
	Flood     bool     // it banned its reporter, for more than floodReports in a day
	Reporters int      // the reporters counting toward a ban of the person reported, after it (none waiting a day after a ban)
}

// ruling is a ban the rule decided: of key, named name, at the time of the
// report that made it, by the reporters' names or for too many reports.
type ruling struct {
	Key   string
	Name  string
	At    time.Time
	By    []string
	Flood bool
}

// note is the comment of the ruling's line in the ban file.
func (b ruling) note() string {
	if b.Flood {
		return "automatisch " + stamp(b.At) + ": " + oneLine(b.Name) + ", meer dan 10 meldingen op een dag"
	}
	names := make([]string, len(b.By))
	for i, n := range b.By {
		names[i] = oneLine(n)
	}
	return "automatisch " + stamp(b.At) + ": " + oneLine(b.Name) + ", gemeld door " + and(names)
}

// judgement is the rule applied: a verdict per report, the bans it holds
// that the ban file lacks, and per key the reporters whose reports count
// toward a ban of it (one who helped make a ban in the last day among
// them, waiting).
type judgement struct {
	verdicts []verdict
	add      []ruling
	counting map[string]int
}

// tally is what the rule keeps of a device key.
type tally struct {
	banned  bool
	ruled   *ruling     // the rule's ban that holds, nil for none or a ban by hand
	by      []string    // the keys of the reporters counting toward a ban
	names   []string    // their names
	filed   []time.Time // their reports since their last lift, of the last day
	charged []time.Time // when a ban they helped make came
}

// The kinds of event, in their order at one time.
const (
	evLift = iota
	evHand
	evReport
)

type event struct {
	at   time.Time
	kind int
	key  string // a lift's or a ban's
	i    int    // a report's index
}

// decide applies the rule to reps, a game's report records in the order
// of its log, and its ban file f. The events are the reports, the lifts f
// marks, and its bans by hand, at the time their comment gives (else from
// the key's last lift, or from the start); a ban by hand that was lifted
// counts from the time its lift's comment gives. The bans the rule made
// are not events: it makes them again.
func decide(reps []record, f *banFile) judgement {
	var evs []event
	last := map[string]time.Time{} // the last lift of a key
	for _, l := range f.lifts {
		if l.hand && !l.since.IsZero() && l.since.Before(l.at) {
			evs = append(evs, event{at: l.since, kind: evHand, key: l.key})
		}
		evs = append(evs, event{at: l.at, kind: evLift, key: l.key})
		if l.at.After(last[l.key]) {
			last[l.key] = l.at
		}
	}
	for _, b := range f.bans {
		if b.Key != "" && b.Hand {
			evs = append(evs, event{at: maxTime(b.At, last[b.Key]), kind: evHand, key: b.Key})
		}
	}
	for i, r := range reps {
		evs = append(evs, event{at: r.At, kind: evReport, i: i})
	}
	slices.SortStableFunc(evs, func(a, b event) int {
		return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.kind, b.kind))
	})

	people := map[string]*tally{}
	var order []string // the keys in the order the rule met them
	of := func(k string) *tally {
		p := people[k]
		if p == nil {
			p = &tally{}
			people[k] = p
			order = append(order, k)
		}
		return p
	}
	j := judgement{verdicts: make([]verdict, len(reps)), counting: map[string]int{}}
	for _, e := range evs {
		switch e.kind {
		case evLift:
			p := of(e.key)
			p.banned, p.ruled, p.by, p.names, p.filed = false, nil, nil, nil, nil
		case evHand:
			p := of(e.key)
			p.banned, p.ruled, p.by, p.names = true, nil, nil, nil
		case evReport:
			r, v := &reps[e.i], &j.verdicts[e.i]
			byKey, ofKey := keyOf(r.By), keyOf(r.Of)
			var by *tally
			if byKey != "" {
				by = of(byKey)
				if !by.banned {
					by.filed = append(since(by.filed, r.At), r.At)
					if len(by.filed) > floodReports {
						by.banned, by.by, by.names = true, nil, nil
						by.ruled = &ruling{Key: byKey, Name: r.By.Name, At: r.At, Flood: true}
						v.Flood = true
					}
				}
			}
			switch {
			case ofKey == "":
				v.Why = "nokey"
			case by == nil:
				v.Why = "anon"
			case byKey == ofKey:
				v.Why = "self"
			case by.banned:
				v.Why = "banned"
			case by.chargedAt(r.At):
				v.Why = "charged"
			case of(ofKey).banned:
				v.Why = "already"
			default:
				x := of(ofKey)
				v.Counts = true
				if !slices.Contains(x.by, byKey) {
					x.by, x.names = append(x.by, byKey), append(x.names, r.By.Name)
				}
				// Of the reporters, those who helped make a ban in the
				// last day wait: their reports count again a day later.
				var keys, names []string
				for n, k := range x.by {
					if !of(k).chargedAt(r.At) {
						keys, names = append(keys, k), append(names, x.names[n])
					}
				}
				v.Reporters = len(keys)
				if len(keys) >= banReporters {
					x.banned = true
					x.ruled = &ruling{Key: ofKey, Name: r.Of.Name, At: r.At, By: names}
					for _, k := range keys {
						of(k).charged = append(of(k).charged, r.At)
					}
					v.Banned, x.by, x.names = names, nil, nil
				}
			}
			if ofKey != "" && !v.Counts {
				v.Reporters = len(of(ofKey).by)
			}
		}
	}
	for _, k := range order {
		p := people[k]
		if p.banned && p.ruled != nil && f.banned(k) == nil {
			j.add = append(j.add, *p.ruled)
		}
		if len(p.by) > 0 {
			j.counting[k] = len(p.by)
		}
	}
	slices.SortStableFunc(j.add, func(a, b ruling) int { return a.At.Compare(b.At) })
	return j
}

// chargedAt reports whether p helped make a ban in the day up to t.
func (p *tally) chargedAt(t time.Time) bool {
	return slices.ContainsFunc(p.charged, func(c time.Time) bool { return t.Sub(c) < ruleDay })
}

// since is ts without the times a day or more before t.
func since(ts []time.Time, t time.Time) []time.Time {
	return slices.DeleteFunc(ts, func(x time.Time) bool { return t.Sub(x) >= ruleDay })
}

// keyOf is the device key of a person of a record, "" for none.
func keyOf(p *player) string {
	if p == nil || !validKey(p.Key) {
		return ""
	}
	return p.Key
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// and joins names as Dutch does: "Anna, Bram en Cor".
func and(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " en " + names[len(names)-1]
}
