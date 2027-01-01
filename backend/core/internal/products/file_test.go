package products

import "testing"

// Two columns with one heading would leave one of them without a value.
func TestHeadingsOfFiles(t *testing.T) {
	for _, k := range kinds {
		seen := map[string]bool{"name": true, "short name": true}
		for _, f := range FileFields(k.Kind) {
			if seen[f.Heading] {
				t.Errorf("%s: %q (%s) is there twice", k.Kind, f.Heading, f.Name)
			}
			seen[f.Heading] = true
		}
	}
}
