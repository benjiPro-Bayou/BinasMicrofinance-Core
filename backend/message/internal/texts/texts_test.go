package texts

import (
	"strings"
	"testing"

	"binascore.local/backend/platform/inside"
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

func TestFill(t *testing.T) {
	got, err := Fill("[code] is your code, [name]. [Not a field]", map[string]string{"code": "012345", "name": "[code]"})
	if err != nil || got != "012345 is your code, [code]. [Not a field]" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Fill("[code] and [amount]", map[string]string{"code": "1"}); err == nil {
		t.Error("a missing value was sent as it is")
	}
}

func TestMissingLanguageUsesTheMainOne(t *testing.T) {
	r := inside.Rule{Texts: []inside.Text{{Language: "en", Body: "x"}, {Language: "am", Body: "y"}}}
	for language, want := range map[string]string{"am": "y", "so": "x", "en": "x"} {
		if got, ok := Choose(r, language, "en"); !ok || got.Body != want {
			t.Errorf("%s: %+v", language, got)
		}
	}
	if _, ok := Choose(inside.Rule{}, "en", "en"); ok {
		t.Error("a kind without a text has one")
	}
}
