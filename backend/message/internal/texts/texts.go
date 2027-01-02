// Package texts turns a text with fields into the text for one person and
// counts what it costs as an SMS.
package texts

import (
	"fmt"
	"regexp"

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
