package secrets

import (
	"os"
	"strings"
	"testing"

	"binascore.local/backend/platform/vault"
)

// The page shows a sentence for every line of the policies.
func TestEveryRuleHasASentence(t *testing.T) {
	for _, program := range []string{"core", "message", "report", "partner"} {
		b, err := os.ReadFile("../../../../deploy/vault/policies/" + program + "-app.hcl")
		if err != nil {
			t.Fatal(err)
		}
		rules := vault.ReadRules(strings.ReplaceAll(string(b), "INSTITUTION", "sample"))
		if want := strings.Count(string(b), "\npath ") + strings.Count(string(b[:5]), "path "); len(rules) != want {
			t.Errorf("%s: %d of %d rules", program, len(rules), want)
		}
		for _, text := range words(rules, "sample") {
			if strings.Contains(text, "/") {
				t.Errorf("%s: no sentence for %s", program, text)
			}
		}
	}
	if got := words([]vault.Rule{{Path: "secret/data/other", May: []string{"read"}}}, "sample"); got[0] != "secret/data/other: read" {
		t.Errorf("an unknown rule is hidden: %v", got)
	}
}
