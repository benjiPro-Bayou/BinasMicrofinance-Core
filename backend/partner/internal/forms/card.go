package forms

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ISO 8583, version 1987: four digits for the kind of message, a map that says
// which fields are there, and the fields one after the other. All of it is
// written as text, the map as 16 or 32 hexadecimal signs. A partner that wants
// another writing needs its own form here.

type cardField struct {
	length  int  // the fixed length, or the most for one with its length in front
	before  int  // digits of the length in front, 0 for a fixed one
	numbers bool // digits only, filled with zeros from the left
}

var cardFields = map[int]cardField{
	2: {19, 2, true}, 3: {6, 0, true}, 4: {12, 0, true}, 5: {12, 0, true}, 6: {12, 0, true}, 7: {10, 0, true}, 11: {6, 0, true}, 12: {6, 0, true}, 13: {4, 0, true},
	14: {4, 0, true}, 15: {4, 0, true}, 18: {4, 0, true}, 19: {3, 0, true}, 22: {3, 0, true}, 24: {3, 0, true}, 25: {2, 0, true}, 28: {9, 0, false}, 32: {11, 2, true}, 33: {11, 2, true},
	37: {12, 0, false}, 38: {6, 0, false}, 39: {2, 0, false}, 41: {8, 0, false}, 42: {15, 0, false}, 43: {40, 0, false}, 48: {999, 3, false}, 49: {3, 0, false}, 54: {120, 3, false},
	60: {999, 3, false}, 61: {999, 3, false}, 62: {999, 3, false}, 63: {999, 3, false}, 70: {3, 0, true}, 90: {42, 0, true}, 95: {42, 0, false}, 102: {28, 2, false}, 103: {28, 2, false},
	104: {100, 3, false}, 120: {999, 3, false}, 123: {999, 3, false}, 125: {999, 3, false}, 126: {999, 3, false}, 127: {999, 3, false},
}

var (
	onlyDigits = regexp.MustCompile(`^[0-9]+$`)
	cardKind   = regexp.MustCompile(`^[0-9]{4}$`)
	plainText  = regexp.MustCompile(`^[\x20-\x7e]*$`)
)

func packCard(kind string, pairs []pair) ([]byte, error) {
	if !cardKind.MatchString(kind) {
		return nil, setting("the kind of a card message has four digits, such as 0200")
	}
	values := map[int]string{}
	for _, p := range pairs {
		n, err := strconv.Atoi(p.place)
		f, known := cardFields[n]
		if err != nil || !known {
			return nil, setting("%s: this field is not known", p.place)
		}
		if _, there := values[n]; there {
			return nil, setting("%s: this place has a value already", p.place)
		}
		switch {
		case !plainText.MatchString(p.value):
			return nil, setting("%s: only plain letters and digits can go in a card message", p.place)
		case f.numbers && !onlyDigits.MatchString(p.value):
			return nil, setting("%s: this field takes only digits", p.place)
		case len(p.value) > f.length:
			return nil, setting("%s: this field takes at most %d signs", p.place, f.length)
		}
		value := p.value
		switch {
		case f.before > 0:
			value = fmt.Sprintf("%0*d%s", f.before, len(value), value)
		case f.numbers:
			value = strings.Repeat("0", f.length-len(value)) + value
		default:
			value += strings.Repeat(" ", f.length-len(value))
		}
		values[n] = value
	}
	var bits [16]byte
	size := 8
	var body strings.Builder
	for n := 2; n <= 128; n++ {
		if value, there := values[n]; there {
			bits[(n-1)/8] |= 0x80 >> ((n - 1) % 8)
			body.WriteString(value)
			if n > 64 {
				size = 16
				bits[0] |= 0x80 // a second map follows
			}
		}
	}
	return fmt.Appendf(nil, "%s%X%s", kind, bits[:size], body.String()), nil
}

func readCard(body []byte) (func(string) (string, bool), error) {
	text := string(body)
	wrong := setting("the answer is no card message")
	if len(text) < 20 || !cardKind.MatchString(text[:4]) {
		return nil, wrong
	}
	first, err := strconv.ParseUint(text[4:20], 16, 64)
	if err != nil {
		return nil, wrong
	}
	maps, at := []uint64{first}, 20
	if first>>63 == 1 {
		if len(text) < 36 {
			return nil, wrong
		}
		second, err := strconv.ParseUint(text[20:36], 16, 64)
		if err != nil {
			return nil, wrong
		}
		maps, at = append(maps, second), 36
	}
	values := map[string]string{"0": text[:4]}
	for m, bits := range maps {
		for b := range 64 {
			n := m*64 + b + 1
			if bits>>(63-b)&1 == 0 || n == 1 {
				continue
			}
			f, known := cardFields[n]
			if !known { // its length is not known, so all after it is unreadable
				return nil, wrong
			}
			length := f.length
			if f.before > 0 {
				if at+f.before > len(text) || !onlyDigits.MatchString(text[at:at+f.before]) {
					return nil, wrong
				}
				length, _ = strconv.Atoi(text[at : at+f.before])
				at += f.before
				if length > f.length {
					return nil, wrong
				}
			}
			if at+length > len(text) {
				return nil, wrong
			}
			values[strconv.Itoa(n)] = text[at : at+length]
			at += length
		}
	}
	if at != len(text) {
		return nil, wrong
	}
	return func(place string) (string, bool) {
		v, there := values[place]
		return v, there
	}, nil
}
