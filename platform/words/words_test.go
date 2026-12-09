package words

import (
	"strings"
	"testing"
)

// TestOffensive: the names people type pass, Dutch, English and other
// first names and surnames among them that hold a listed word or look like
// one (Dick, Kutlu, Eikelenboom, Scunthorpe, Pornthip, Prick, the double
// surname Kan-Kerkhof, Schwarzenegger), words of the card games, and the
// words of the allowlist; the names that hold a listed word are refused,
// in upper case, with accents, look-alike letters, digits and symbols for
// letters, letters repeated, and spelled out or broken up (the double
// surname too, in other parts than Kan-Kerkhof), and the words of an
// entry in a row with spaces between (Sieg Heil). Under a millisecond.
func TestOffensive(t *testing.T) {
	pass := []string{
		// Names.
		"Kees", "Klaas", "Sjoerd", "Dick", "Cock", "Willy", "Fokke", "Fanny", "Janus", "Steef", "Steefje",
		"Hoeksema", "Teering", "De Kock", "Hancock", "Fokker", "Pikkemaat", "Eikelenboom", "Klootwijk", "Sluiter", "Sluter",
		"Fagel", "Lulofs", "Lulu", "Kutlu", "Yakut", "Kunt", "Nazia", "Nazir", "Kshitij", "Shital", "Fukuda",
		"Dick Anker", "Jan-Willem", "Anne-Marie", "J.P. de Vries", "Kees de Visser", "Bakker Vera",
		"Opa Dirk", "Tante Truus", "Juf Jannie", "Fatima", "Mohammed", "Gönül", "Zoë", "Ilse", "Inge",
		"Niger", "Nigeria", "Mongolië", "Scunthorpe", "Dickens", "Penninx", "Speler", "Kees2",
		"Anna95", "Piet 007", "Jan 1", "Kees ❤️ Anna", "🏳️‍🌈 Kim", "K", "A B", "Jos & Ria",
		"Kan-Kerkhof", "van der Kan-Kerkhof", "Kan-Kerkhofs", "Pornthip", "Pornchai", "Prick", "Schwarzenegger", "Sieg", "Heil",
		"Kees Heil", "Siegfried Heil", "Godfried", "God", "Verdonk",
		// Words.
		"pesten", "negeren", "negeer", "genegeerd", "kleren", "klerenkast", "knikker", "knikkeren",
		"catering", "watering", "lullig", "kont", "slag", "slagroom", "troef", "roem", "kraai", "armoede",
		"Vuile was", "Pech", "Goed gespeeld",
	}
	refuse := []string{
		// The words, at the start, in the middle, at the end.
		"kanker", "Kanker Kees", "Kees kanker", "kankerlijer", "dikkekanker", "tering", "teringlijer",
		"tyfus", "klere", "klerelijer", "pleuris", "lul", "dikkelul", "boerenlul", "kut", "hoer", "kuthoer",
		"hoerenloper", "slet", "teef", "trut", "eikel", "klootzak", "klootzakken", "mongool", "debiel",
		"neger", "negerzoen", "nikker", "flikker", "nazi", "fuck", "motherfucker", "shit", "cunt", "bitch",
		"nigger", "faggot", "Jan de Lul", "lul-de-behanger", "kike", "Nazi",
		"Godver", "Godverdomme", "Godverdomse", "porn", "porno", "pornoster", "pornstar", "Kankerkhof", "Kan-Ker",
		"Kank-Erkhof", "Ka-Nkerkhof", "k a n k e r k h o f", "kan-ker-khof",
		// Words in a row, with spaces or none.
		"Sieg Heil", "sieg  heil", "SIEG HEIL", "Siegheil", "sieg-heil", "s i e g h e i l", "Sieg Heil Kees",
		// Case, accents, look-alike letters, other alphabets.
		"KANKER", "KaNkEr", "kánkér", "ka\u0301nker", "k\u0430nk\u0435r" /* Cyrillic a and e */, "ＫＡＮＫＥＲ",
		"𝓴𝓪𝓷𝓴𝓮𝓻", "ⓚⓐⓝⓚⓔⓡ", "\u1D0B\u1D00\u0274\u1D0B\u1D07\u0280" /* small capitals */, "ƒuck", "fück",
		// Digits and symbols for letters.
		"k4nk3r", "sh1t", "$lut", "@nus", "lu1", "n1gger", "h03r", "7ering", "8itch",
		// Letters repeated.
		"kaaaankerrr", "fuuuuck", "lullll", "kuuut", "kkkanker",
		// Spelled out or broken up.
		"k a n k e r", "k.a.n.k.e.r", "k-a-n-k-e-r", "k_a_n_k_e_r", "k. a. n. k. e. r.", "kan-ker",
		"kan.ker", "kan_ker", "kan😀ker", "kan\u200Bker", "kan\u00ADker", "Jan k u t", "k.u.t", "f u c k",
		"dikke-kan.ker", "l.u.l",
	}
	for _, name := range pass {
		if Offensive(name) {
			t.Errorf("%q refused", name)
		}
	}
	for _, name := range refuse {
		if !Offensive(name) {
			t.Errorf("%q passed", name)
		}
	}
}

// TestList: list.txt reads, has no entry twice, holds about 150 to 300
// entries, and each entry matches itself; each allowed word holds a hit
// of the list, so it is needed. Under a millisecond.
func TestList(t *testing.T) {
	l, err := parse(listText)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	n := 0
	for _, line := range strings.Split(listText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if seen[line] {
			t.Errorf("%q twice", line)
		}
		seen[line] = true
		n++
		word := strings.Trim(line, "+*")
		if line[0] == '+' {
			if Offensive(word) {
				t.Errorf("allowed %q refused", word)
			}
			w := letters(word)
			if !(&list{}).hit(&l.first, w, 1, 1<<len(w), true, false) {
				t.Errorf("allowed %q holds no hit: not needed", word)
			}
		} else if !Offensive(word) {
			t.Errorf("%q passes", word)
		}
	}
	if n < 150 || n > 300 {
		t.Errorf("%d entries", n)
	}
	for _, bad := range []string{"Kut", "+ku t", "kut-je", "ku  t", "* kut", "+kleren-", "+kleren*", "**", "kut4"} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%q read", bad)
		}
	}
}

// letters is the masks of a word of plain letters, spaces and hyphens
// left out.
func letters(w string) []uint32 {
	var ms []uint32
	for _, c := range w {
		if c != ' ' && c != '-' {
			ms = append(ms, bit(c))
		}
	}
	return ms
}

// TestLetter: the fold of Letter and Stroke, which the table's "(AI)" check
// shares. Under a millisecond.
func TestLetter(t *testing.T) {
	for in, want := range map[rune]rune{
		'k': 'k', 'K': 'k', 'Ａ': 'a', 'ａ': 'a', 'é': 'e', 'Ø': 'o', 'ß': 's', '\u0410': 'a', '\u0456': 'i',
		'\u03BF': 'o', 'ᴀ': 'a', 'ⁱ': 'i', 'Ⅰ': 'i', '𝐀': 'a', '𝔷': 'z', '𝚣': 'z', 'Ⓩ': 'z', '🅰': 'a', 'ℕ': 'n', 'ℎ': 'h',
		'1': 0, '|': 0, '(': 0, ' ': 0, '😀': 0, '\u0436': 0, '中': 0,
	} {
		if got := Letter(in); got != want {
			t.Errorf("Letter(%q) = %q, want %q", in, got, want)
		}
	}
	for _, r := range "|｜∣ǀ\u04C0\u04CF" {
		if !Stroke(r) {
			t.Errorf("%q is no stroke", r)
		}
	}
	if Stroke('l') || Stroke('1') {
		t.Error("l or 1 a stroke")
	}
}

// BenchmarkOffensive: two names of 20 characters that pass, the cost at
// every create and join: an ordinary one, and one spelled out letter by
// letter, the most work.
func BenchmarkOffensive(b *testing.B) {
	theList()
	for _, name := range []string{"Kees de Vries-Bakker", "k.a.n.k.e.n.d.e k.a."} {
		b.Run(strings.Fields(name)[0], func(b *testing.B) {
			for b.Loop() {
				Offensive(name)
			}
		})
	}
}
