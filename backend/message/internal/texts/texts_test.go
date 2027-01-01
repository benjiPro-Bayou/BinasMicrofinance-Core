package texts

import (
	"testing"

	"binascore.local/backend/platform/inside"
)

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
