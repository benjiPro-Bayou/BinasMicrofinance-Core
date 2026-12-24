package action

import (
	"reflect"
	"testing"
)

func TestCatalogue(t *testing.T) {
	good := Definition{Name: "ledger.journal_entry.create", Kind: Money, Text: "Enter a journal entry"}
	c, err := NewCatalogue([]Definition{good})
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := c.Find(good.Name); !ok || !reflect.DeepEqual(d, good) {
		t.Errorf("Find: %v %v", d, ok)
	}
	bad := map[string][]Definition{
		"two parts":    {{Name: "ledger.create", Kind: Change, Text: "x"}},
		"upper case":   {{Name: "Ledger.entry.create", Kind: Change, Text: "x"}},
		"unknown kind": {{Name: "a.b.c", Kind: "free", Text: "x"}},
		"no text":      {{Name: "a.b.c", Kind: View}},
		"needs change": {good, {Name: "a.b.c", Kind: Change, Text: "x", Needs: []Name{good.Name}}},
		"twice":        {good, good},
	}
	for name, list := range bad {
		if _, err := NewCatalogue(list); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
