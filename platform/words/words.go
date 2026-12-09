// Package words tells whether a name holds a word that has no place at a
// table of strangers: Dutch and English profanity, sexual words, insults
// and slurs, and the Dutch curses with a disease (list.txt). It reads a
// name as a person does: case, accents, look-alike letters, digits and
// symbols for letters (k4nk3r), letters repeated (kaaanker) and a word
// spelled out or broken up (k a n k e r, kan-ker) make no difference
// (docs/server.md#platformwords). Letter and Stroke are the fold the
// table's "(AI)" check shares.
package words

import (
	_ "embed"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"sync"
	"unicode"
)

//go:embed list.txt
var listText string

// maxLetters bounds the letters of a name that are read; the table's
// names have at most 20 characters.
const maxLetters = 63

// part is a run of letters of a name, ms[from:to], with space telling
// whether whitespace came between it and the part before.
type part struct {
	from, to int
	space    bool
}

// Offensive reports whether name holds a word of the list. Each run of
// letters is a word. A chain of them counts as well, read from the start
// of one of its parts: runs with no whitespace between them (kan-ker,
// k.a.n.k.e.r, kan😀ker) and single letters apart (k a n k e r), so that
// two words side by side ("Dick Anker") do not make one; only an entry
// of words in a row reads across spaces (Sieg Heil).
func Offensive(name string) bool {
	// ms has each letter as the set of letters it reads as; parts the runs.
	var mbuf [maxLetters]uint32
	var pbuf [maxLetters]part
	ms, parts := mbuf[:0], pbuf[:0]
	open, space := false, false
	for _, r := range name {
		if m := mask(r); m != 0 {
			if len(ms) == maxLetters {
				break
			}
			if !open {
				parts = append(parts, part{from: len(ms), space: space})
				open, space = true, false
			}
			ms = append(ms, m)
			parts[len(parts)-1].to = len(ms)
		} else if !unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
			// Anything else ends a run, but marks, joiners and other
			// invisible characters.
			open = false
			space = space || unicode.IsSpace(r)
		}
	}
	l := theList()
	for _, p := range parts {
		w := ms[p.from:p.to]
		if l.hit(&l.first, w, 1, 1<<len(w), true, false) {
			return true
		}
	}
	// The words in a row of an entry with a space (sieg heil): from the
	// start of a part to the end of one, across anything between.
	if len(parts) > 0 {
		var starts, ends uint64
		for _, p := range parts {
			starts |= 1 << p.from
			ends |= 1 << p.to
		}
		if l.hit(&l.spans, ms, starts, ends, false, true) {
			return true
		}
	}
	for i := 0; i < len(parts); {
		j := i + 1
		for j < len(parts) && chained(parts[j-1], parts[j]) {
			j++
		}
		if j-i > 1 {
			from := parts[i].from
			var starts, ends uint64
			for _, p := range parts[i:j] {
				starts |= 1 << (p.from - from)
				ends |= 1 << (p.to - from)
			}
			if l.hit(&l.first, ms[from:parts[j-1].to], starts, ends, false, true) {
				return true
			}
		}
		i = j
	}
	return false
}

// chained reports whether part b, after a, belongs to a's chain: with no
// whitespace between them, or both a single letter.
func chained(a, b part) bool {
	return !b.space || a.to-a.from == 1 && b.to-b.from == 1
}

// bit is the set of one letter, 'a' to 'z'.
func bit(c rune) uint32 { return 1 << (c - 'a') }

// mask is the set of letters r reads as: its Letter, both i and l for a
// Stroke or a 1, a digit or symbol written for a letter; 0 for none.
func mask(r rune) uint32 {
	if c := Letter(r); c != 0 {
		return bit(c)
	}
	if r == '1' || Stroke(r) {
		return bit('i') | bit('l')
	}
	switch r {
	case '0':
		return bit('o')
	case '3', '€':
		return bit('e')
	case '4', '@':
		return bit('a')
	case '5', '$':
		return bit('s')
	case '7':
		return bit('t')
	case '8':
		return bit('b')
	}
	return 0
}

// run is a letter of an entry and how often it is written in a row.
type run struct {
	bit uint32
	n   int
}

// entry is one line of the list.
type entry struct {
	runs    []run
	atStart bool // only from the start of a word: the whole word and a stem
	atEnd   bool // only to the end of a word: the whole word and an ending
}

// list is list.txt read: its entries by their first letter, those of
// words in a row apart (spans), and the allowed words, those allowed only
// where written in parts apart (allowChain, each by its parts).
type list struct {
	first      [26][]entry
	spans      [26][]entry
	allow      [][]run
	allowChain [][][]run
}

// theList reads list.txt when a name is first checked.
var theList = sync.OnceValue(func() *list {
	l, err := parse(listText)
	if err != nil {
		panic("words: list.txt: " + err.Error())
	}
	return l
})

// parse reads a list in the form of list.txt.
func parse(text string) (*list, error) {
	l := &list{}
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		allowed := line[0] == '+'
		word := strings.TrimPrefix(line, "+")
		e := entry{atStart: !strings.HasPrefix(word, "*"), atEnd: !strings.HasSuffix(word, "*")}
		word = strings.TrimSuffix(strings.TrimPrefix(word, "*"), "*")
		if allowed && (!e.atStart || !e.atEnd) {
			return nil, fmt.Errorf("line %d: an allowed word has no *", n+1)
		}
		// A space between the words of an entry, a hyphen between the parts
		// of an allowed word (a cut: where a part ends among the runs).
		span, chain, gap := false, false, true
		var cuts []int
		for _, c := range word {
			switch {
			case c == ' ' && !allowed || c == '-' && allowed:
				if gap {
					return nil, fmt.Errorf("line %d: %q has a space or hyphen out of place", n+1, word)
				}
				span, chain, gap = span || c == ' ', chain || c == '-', true
				if c == '-' {
					cuts = append(cuts, len(e.runs))
				}
				continue
			case c < 'a' || c > 'z':
				return nil, fmt.Errorf("line %d: %q is not a to z", n+1, word)
			}
			gap = false
			if k := len(e.runs) - 1; k >= 0 && e.runs[k].bit == bit(c) && !slices.Contains(cuts, len(e.runs)) {
				e.runs[k].n++
			} else {
				e.runs = append(e.runs, run{bit(c), 1})
			}
		}
		if len(e.runs) == 0 || gap {
			return nil, fmt.Errorf("line %d: no word, or a space or hyphen at its end", n+1)
		}
		switch k := word[0] - 'a'; {
		case chain:
			parts, from := make([][]run, 0, len(cuts)+1), 0
			for _, c := range append(cuts, len(e.runs)) {
				parts = append(parts, e.runs[from:c])
				from = c
			}
			l.allowChain = append(l.allowChain, parts)
		case allowed:
			l.allow = append(l.allow, e.runs)
		case span:
			l.spans[k] = append(l.spans[k], e)
		default:
			l.first[k] = append(l.first[k], e)
		}
	}
	return l, nil
}

// hit reports whether an entry of first matches in w, a word or a chain
// (chain) or the whole name: from a start in starts, or with inner from
// inside a word too where the entry lets it; to an end in ends where the
// entry asks for one. A match inside an allowed word is none, and in a
// chain or the whole name neither is one inside a word allowed in parts,
// written in those parts (allowedParts).
func (l *list) hit(first *[26][]entry, w []uint32, starts, ends uint64, inner, chain bool) bool {
	for s := range w {
		atStart := starts&(1<<s) != 0
		if !atStart && !inner {
			continue
		}
		for m := w[s]; m != 0; m &= m - 1 {
			for _, e := range first[bits.TrailingZeros32(m)] {
				if e.atStart && !atStart {
					continue
				}
				want := ^uint64(0)
				if e.atEnd {
					want = ends
				}
				if end := match(e.runs, w, s, want); end >= 0 && !l.allowed(w, s, end) &&
					!(chain && l.allowedParts(w, starts, ends, s, end)) {
					return true
				}
			}
		}
	}
	return false
}

// allowed reports whether w[s:end] lies inside a word of allow.
func (l *list) allowed(w []uint32, s, end int) bool {
	for _, a := range l.allow {
		for t := 0; t <= s; t++ {
			if match(a, w, t, ^uint64(0)<<end) >= 0 {
				return true
			}
		}
	}
	return false
}

// allowedParts reports whether w[s:end] lies inside parts of a chain or
// the whole name (a part from a start in starts to the next end in ends)
// that are, one for one, the parts of a word of allowChain, the last of
// which may run on within its part: Kan-Kerkhof and Kan-Kerkhofs, not
// Kank-Erkhof, kan-ker-khof or k a n k e r k h o f.
func (l *list) allowedParts(w []uint32, starts, ends uint64, s, end int) bool {
	for _, a := range l.allowChain {
		for t := 0; t <= s; t++ {
			if starts&(1<<t) == 0 {
				continue
			}
			k := t
			for n, p := range a {
				next := k + 1 + bits.TrailingZeros64(ends>>(k+1))
				if next > len(w) {
					k = -1
					break
				}
				want := uint64(1) << next
				if n == len(a)-1 {
					want = uint64(1)<<(next+1) - 1 // up to its part's end
				}
				if k = match(p, w, k, want); k < 0 {
					break
				}
			}
			if k >= end {
				return true
			}
		}
	}
	return false
}

// match matches rs at w[s:]: a run takes as many letters as it has or
// more, the most first. It returns the end of the first match that ends
// in ends (a bit per position), or -1.
func match(rs []run, w []uint32, s int, ends uint64) int {
	if len(rs) == 0 {
		if ends&(1<<s) != 0 {
			return s
		}
		return -1
	}
	k := s
	for k < len(w) && w[k]&rs[0].bit != 0 {
		k++
	}
	for j := k; j-s >= rs[0].n; j-- {
		if e := match(rs[1:], w, j, ends); e >= 0 {
			return e
		}
	}
	return -1
}

// Letter returns the plain lowercase letter, 'a' to 'z', that r is or
// looks like: an ASCII letter in either case, a full-width one, one with
// accents, a Greek or Cyrillic letter of the same shape, a small capital,
// a modifier, superscript or subscript letter, a letter of the
// mathematical alphabets (𝐤, 𝓴, 𝕜) or one in a circle or square. It
// returns 0 for anything else, a Stroke included.
func Letter(r rune) rune {
	switch {
	case 'a' <= r && r <= 'z':
		return r
	case 'A' <= r && r <= 'Z':
		return r - 'A' + 'a'
	case r < 0x80:
		return 0
	case 0xFF21 <= r && r <= 0xFF3A: // full width
		return r - 0xFF21 + 'a'
	case 0xFF41 <= r && r <= 0xFF5A:
		return r - 0xFF41 + 'a'
	case 0x1D400 <= r && r <= 0x1D6A3: // mathematical alphabets, A to Z and a to z each
		return (r-0x1D400)%26 + 'a'
	case 0x249C <= r && r <= 0x24B5: // ⒜
		return r - 0x249C + 'a'
	case 0x24B6 <= r && r <= 0x24CF: // Ⓐ
		return r - 0x24B6 + 'a'
	case 0x24D0 <= r && r <= 0x24E9: // ⓐ
		return r - 0x24D0 + 'a'
	case 0x1F130 <= r && r <= 0x1F149: // 🄰
		return r - 0x1F130 + 'a'
	case 0x1F150 <= r && r <= 0x1F169: // 🅐
		return r - 0x1F150 + 'a'
	case 0x1F170 <= r && r <= 0x1F189: // 🅰
		return r - 0x1F170 + 'a'
	}
	return lookalikes()[r]
}

// Stroke reports whether r is a vertical stroke that reads as an I as
// well as an l: the bar and its full-width and mathematical forms, the
// click letter ǀ and the Cyrillic palochka.
func Stroke(r rune) bool {
	switch r {
	case '|', '\uFF5C', '\u2223', '\u01C0', '\u04C0', '\u04CF':
		return true
	}
	return false
}

// lookalikes maps the letters of Letter that no range covers to the
// letter they read as.
var lookalikes = sync.OnceValue(func() map[rune]rune {
	m := map[rune]rune{}
	for _, l := range [...]struct {
		to   rune
		from string
	}{
		// Latin with accents, Greek, Cyrillic, small capitals,
		// modifiers, superscripts and subscripts, and the letterlike
		// symbols that fill the mathematical alphabets' gaps (ℎ, ℂ).
		{'a', "ªÀÁÂÃÄÅàáâãäåĀāĂăĄąǍǎȀȁȂȃȦȧ\u0251\u0391\u03B1\u0410\u0430\u04D0\u04D1\u04D2\u04D3\u1D00\u1D2C\u1D43\u2090"},
		{'b', "\u0392\u03B2\u0412\u0432\u042C\u044C\u0299\u1D2E\u1D47\u212C"},
		{'c', "ÇçĆćĈĉĊċČč\u03F2\u03F9\u0421\u0441\u1D04\u1D9C\u2102\u212D"},
		{'d', "ÐĎďĐđ\u0501\u1D05\u1D30\u1D48"},
		{'e', "ÈÉÊËèéêëĒēĔĕĖėĘęĚěȄȅȆȇȨȩ\u0395\u03B5\u0415\u0435\u0401\u0451\u0404\u0454\u1D07\u1D31\u1D49\u2091\u212F\u2130"},
		{'f', "ƒ\uA730\u1DA0\u2131"},
		{'g', "ĜĝĞğĠġĢģǦǧǴǵ\u0262\u1D33\u1D4D\u210A"},
		{'h', "ĤĥĦħ\u0397\u041D\u043D\u04BB\u029C\u1D34\u02B0\u2095\u210B\u210C\u210D\u210E"},
		{'i', "ÌÍÎÏìíîïĨĩĪīĬĭĮįİıǏǐȈȉȊȋ\u0399\u03B9\u0406\u0456\u0407\u0457\u0269\u026A\u1D35\u2071\u1D62\u2160\u2170\u2110\u2111"},
		{'j', "Ĵĵǰ\u0408\u0458\u1D0A\u1D36\u02B2\u2C7C"},
		{'k', "ĶķǨǩ\u039A\u03BA\u041A\u043A\u1D0B\u1D37\u1D4F\u2096"},
		{'l', "ĹĺĻļĽľĿŀŁł\u029F\u1D38\u02E1\u2097\u2113"},
		{'m', "\u039C\u041C\u043C\u1D0D\u1D39\u1D50\u2098\u2133"},
		{'n', "ÑñŃńŅņŇňŉǸǹ\u039D\u03B7\u0274\u1D3A\u207F\u2099\u2115"},
		{'o', "ºÒÓÔÕÖØòóôõöøŌōŎŏŐőǑǒǪǫȌȍȎȏȮȯ\u039F\u03BF\u03C3\u041E\u043E\u1D0F\u1D3C\u1D52\u2092\u2134"},
		{'p', "\u03A1\u03C1\u0420\u0440\u1D18\u1D3E\u1D56\u209A\u2119"},
		{'q', "\u051B\u211A"},
		{'r', "ŔŕŖŗŘřȐȑȒȓ\u0280\u1D3F\u02B3\u1D63\u211B\u211C\u211D"},
		{'s', "ŚśŜŝŞşŠšȘșßſ\u0405\u0455\uA731\u02E2\u209B"},
		{'t', "ŢţŤťŦŧȚț\u03A4\u03C4\u0422\u0442\u1D1B\u1D40\u1D57\u209C"},
		{'u', "ÙÚÛÜùúûüŨũŪūŬŭŮůŰűŲųǓǔǕǖǗǘǙǚǛǜȔȕȖȗµ\u03BC\u03C5\u1D1C\u1D41\u1D58\u1D64"},
		{'v', "\u03BD\u1D20\u1D5B\u1D65"},
		{'w', "Ŵŵ\u051C\u051D\u03C9\u1D21\u1D42\u02B7"},
		{'x', "\u03A7\u03C7\u0425\u0445\u02E3\u2093"},
		{'y', "ÝýÿŸŶŷȲȳ\u03A5\u03B3\u0423\u0443\u04AE\u04AF\u028F\u02B8"},
		{'z', "ŹźŻżŽž\u0396\u1D22\u1DBB\u2124\u2128"},
	} {
		for _, r := range l.from {
			m[r] = l.to
		}
	}
	return m
})
