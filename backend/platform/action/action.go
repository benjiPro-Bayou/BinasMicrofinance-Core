// Package action names everything a person or a system can do. The role matrix
// (who may) and the approvals (who checks) both use these names, so a name is
// never changed or used again for something else once it was released.
package action

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// Name has the form module.record.verb, for example "ledger.journal_entry.create".
type Name string

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

type Kind string

const (
	// View only reads.
	View Kind = "view"
	// Change changes data and always needs a checker.
	Change Kind = "change"
	// Money moves money and always needs a checker.
	Money Kind = "money"
	// Own is what everybody who signed in may see and do with the own account,
	// such as a new password. It has no checker and no place in the role matrix.
	Own Kind = "own"
	// Guest comes before the sign in, such as the sign in itself.
	Guest Kind = "guest"
)

type Definition struct {
	Name Name
	Kind Kind
	// Text describes the action in plain English for the role matrix.
	Text string
}

// Catalogue holds the actions of all modules of one program.
type Catalogue struct{ byName map[Name]Definition }

// NewCatalogue refuses a wrong name, a wrong kind and a name used twice.
func NewCatalogue(lists ...[]Definition) (*Catalogue, error) {
	c := &Catalogue{byName: map[Name]Definition{}}
	for _, list := range lists {
		for _, d := range list {
			if !namePattern.MatchString(string(d.Name)) {
				return nil, fmt.Errorf("action %q: the form is module.record.verb", d.Name)
			}
			if !slices.Contains([]Kind{View, Change, Money, Own, Guest}, d.Kind) {
				return nil, fmt.Errorf("action %s: kind %q is not known", d.Name, d.Kind)
			}
			if d.Text == "" {
				return nil, fmt.Errorf("action %s: the text is missing", d.Name)
			}
			if _, exists := c.byName[d.Name]; exists {
				return nil, fmt.Errorf("action %s: used twice", d.Name)
			}
			c.byName[d.Name] = d
		}
	}
	return c, nil
}

func (c *Catalogue) Find(name Name) (Definition, bool) {
	d, ok := c.byName[name]
	return d, ok
}

// All gives the actions sorted by name.
func (c *Catalogue) All() []Definition {
	all := make([]Definition, 0, len(c.byName))
	for _, name := range slices.Sorted(maps.Keys(c.byName)) {
		all = append(all, c.byName[name])
	}
	return all
}
