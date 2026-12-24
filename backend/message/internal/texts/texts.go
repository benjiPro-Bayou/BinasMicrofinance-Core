// Package texts turns a text with fields into the text for one person and
// counts what it costs as an SMS.
package texts

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"

	"binascore.local/backend/platform/inside"
)

var field = regexp.MustCompile(`\[([a-z_]+)\]`)

// Fill puts the values into the fields. A field without a value is an error:
// a client must never get "[amount]".
func Fill(text string, values map[string]string) (string, error) {
	missing := ""
	out := field.ReplaceAllStringFunc(text, func(f string) string {
		v, known := values[f[1:len(f)-1]]
		if !known {
			missing = f
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("the value of %s is missing", missing)
	}
	return out, nil
}

// Choose gives the text in the language, or in the main language when it is
// not ready.
func Choose(r inside.Rule, language, main string) (inside.Text, bool) {
	for _, l := range []string{language, main} {
		for _, t := range r.Texts {
			if t.Language == l {
				return t, true
			}
		}
	}
	return inside.Text{}, false
}

// The letters of the SMS alphabet (GSM 03.38). The second list takes two
// places each. One letter outside both turns the whole message into a form
// with 70 letters. This is why ê costs money and é does not.
const (
	short  = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	double = "^{}\\[~]|€"
)

// Parts counts how many SMS a text needs. The screens count the same way
// (frontend/apps/office-portal/src/shared/sms.ts).
func Parts(text string) int {
	length, one, many := 0, 160, 153
	for _, r := range text {
		switch {
		case strings.ContainsRune(short, r):
			length++
		case strings.ContainsRune(double, r):
			length += 2
		default:
			length, one, many = len(utf16.Encode([]rune(text))), 70, 67
			return parts(length, one, many)
		}
	}
	return parts(length, one, many)
}

func parts(length, one, many int) int {
	if length <= one {
		return 1
	}
	return (length + many - 1) / many
}
