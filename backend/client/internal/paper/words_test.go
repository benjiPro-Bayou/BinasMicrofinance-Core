package paper

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The list in contracts/ is what the translations are taken for, so it has to be all of the page.
func TestWords(t *testing.T) {
	b, err := os.ReadFile("../../../../contracts/texts/statement.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	all := Texts()
	slices.Sort(all)
	if all = slices.Compact(all); !slices.Equal(all, list) {
		want, _ := json.MarshalIndent(all, "", " ")
		t.Errorf("contracts/texts/statement.json is not the list of the page. It should be:\n%s", want)
	}
	if len(words) < 5 {
		t.Errorf("there are only %d languages", len(words))
	}
	for language, texts := range words {
		for _, x := range list {
			if texts[x] == "" {
				t.Errorf("%s has no %q", language, x)
			}
		}
	}
}
