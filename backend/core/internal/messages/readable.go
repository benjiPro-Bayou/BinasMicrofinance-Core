package messages

import (
	"regexp"
	"strings"

	"binascore.local/backend/platform/day"
)

var anAmount = regexp.MustCompile(`^([A-Z]{3} -?)(\d+)(\.\d+)?$`)

// readable writes days and amounts the way people read them, the same in
// every message: 27 Jan 2027 and ETB 1,500.00.
func readable(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for name, v := range values {
		if d, err := day.Parse(v); err == nil {
			v = d.Words()
		} else if p := anAmount.FindStringSubmatch(v); p != nil {
			v = p[1] + commas(p[2]) + p[3]
		}
		out[name] = v
	}
	return out
}

func commas(digits string) string {
	var out strings.Builder
	for n, d := range digits {
		if n > 0 && (len(digits)-n)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(d)
	}
	return out.String()
}
