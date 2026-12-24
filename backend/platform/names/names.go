// Package names compares names of people and companies. The same name is
// written in many ways, so it is first brought into one form.
package names

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Normal gives small letters without marks and one space between words. A name
// in its own letters, such as Amharic, stays readable.
func Normal(parts ...string) string {
	var out strings.Builder
	space := false
	for _, r := range norm.NFKD.String(strings.ToLower(strings.Join(parts, " "))) {
		switch {
		case unicode.Is(unicode.Mn, r), r == '\'', r == '’', r == '`', r == 'ʼ', r == 'ʿ', r == 'ʾ':
			// D'Angelo and Dangelo are one name.
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && out.Len() > 0 {
				out.WriteByte(' ')
			}
			space = false
			out.WriteRune(r)
		default:
			space = true
		}
	}
	return out.String()
}

// Latin says whether a name can be compared with a list in Latin letters.
func Latin(name string) bool {
	return strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) && unicode.Is(unicode.Latin, r) })
}

// form are words that say what kind of company it is, or how a person is
// called, and not who it is.
var form = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`plc ltd limited llc inc incorporated corp corporation co company sc sa gmbh ag bv pvt private pte
		share trading group holding enterprise enterprises the and of mr mrs ms miss dr ato weizero weyzero woizero eng haji hajji sheikh`) {
		form[w] = true
	}
}

var sounds = strings.NewReplacer("ph", "f", "kh", "h", "gh", "g", "ck", "k", "ou", "u", "oo", "u", "ee", "i", "ie", "i", "ei", "i", "dj", "j",
	"q", "k", "c", "k", "w", "u", "y", "i", "z", "s", "x", "ks")

// sound writes a word the way it is heard: Mohammed and Mohamed, Yusuf and
// Youssouf come close to each other.
func sound(word string) string {
	word = sounds.Replace(strings.ReplaceAll(word, "ch", "č"))
	var out strings.Builder
	last := rune(0)
	for _, r := range word {
		if r != last {
			out.WriteRune(r)
		}
		last = r
	}
	if s := out.String(); len(s) > 2 {
		return strings.TrimSuffix(s, "h")
	}
	return out.String()
}

func words(name string) (out [][]rune) {
	all := strings.Fields(name)
	for _, w := range all {
		if !form[w] {
			out = append(out, []rune(sound(w)))
		}
	}
	if out == nil { // a company that is only called "Trading Company"
		for _, w := range all {
			out = append(out, []rune(sound(w)))
		}
	}
	return out
}

// Sound gives the words of a normal form the way they are heard. The database
// uses it to find the names that are worth a comparison.
func Sound(normal string) string {
	var out []string
	for _, w := range words(normal) {
		out = append(out, string(w))
	}
	return strings.Join(out, " ")
}

// Alike compares two names in their normal form: 100 for the same name, also
// with its words in another order, and less the more differs. One of them may
// have more words, because lists often write all names of a person.
func Alike(a, b string) int {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 100
	}
	short, long := words(a), words(b)
	if len(short) > len(long) {
		short, long = long, short
	}
	used := make([]bool, len(long))
	sum := 0
	for _, w := range short {
		best, at := 0, -1
		for n, other := range long {
			if s := same(w, other); !used[n] && s > best {
				best, at = s, n
			}
		}
		if at >= 0 && best >= 80 {
			used[at], sum = true, sum+best
		}
	}
	more := len(long) - len(short)
	score := sum/len(short) - 5*min(more, 4)
	if more > 0 && len(short) == 1 {
		score -= 20 // one word says little
	}
	return max(score, 0)
}

// same compares two words, from 0 to 100, after Jaro and Winkler: letters in
// common near the same place, and more for the same beginning.
func same(a, b []rune) int {
	if string(a) == string(b) {
		return 100
	}
	window := max(max(len(a), len(b))/2-1, 0)
	inA, inB := make([]bool, len(a)), make([]bool, len(b))
	common := 0
	for n, r := range a {
		for m := max(0, n-window); m < min(len(b), n+window+1); m++ {
			if !inB[m] && b[m] == r {
				inA[n], inB[m] = true, true
				common++
				break
			}
		}
	}
	if common == 0 {
		return 0
	}
	turned, m := 0, 0
	for n, r := range a {
		if !inA[n] {
			continue
		}
		for !inB[m] {
			m++
		}
		if r != b[m] {
			turned++
		}
		m++
	}
	// In parts of 1,200, so that no floating point number is needed.
	jaro := (400*common/len(a) + 400*common/len(b) + 400*(2*common-turned)/(2*common))
	begin := 0
	for begin < min(len(a), len(b), 4) && a[begin] == b[begin] {
		begin++
	}
	if jaro > 840 { // 0.7
		jaro += begin * (1200 - jaro) / 10
	}
	return min(jaro/12, 99)
}
