package inside

import (
	"strings"
	"testing"
)

func TestParts(t *testing.T) {
	for _, c := range []struct {
		text string
		want int
	}{
		{"", 1}, {strings.Repeat("a", 160), 1}, {strings.Repeat("a", 161), 2}, {strings.Repeat("a", 306), 2}, {strings.Repeat("a", 307), 3},
		{strings.Repeat("a", 158) + "€", 1}, {strings.Repeat("a", 159) + "€", 2},
		{strings.Repeat("é", 160), 1}, {strings.Repeat("a", 70) + "ê", 2}, {strings.Repeat("a", 69) + "ê", 1},
		{strings.Repeat("ብ", 70), 1}, {strings.Repeat("ብ", 71), 2}, {strings.Repeat("ብ", 134), 2}, {strings.Repeat("ብ", 135), 3},
		{strings.Repeat("😀", 35), 1}, {strings.Repeat("😀", 36), 2},
	} {
		if got := Parts(c.text); got != c.want {
			t.Errorf("%.12s… (%d): %d parts, want %d", c.text, len([]rune(c.text)), got, c.want)
		}
	}
}
