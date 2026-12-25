// Package action names everything a person or a system can do. The role matrix
// (who may) and the approvals (who checks) both use these names, so a name is
// never changed or used again for something else once it was released.
package action

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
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

// Check says when a second person looks at a change.
type Check string

const (
	// Before is the rule: nothing changes until somebody else approves. A new
	// action starts with it because it is the empty value.
	Before Check = ""
	// Afterwards is for a stop: it works at once and is checked then.
	Afterwards Check = "afterwards"
	// Apart is for what has its own second person, or changes nothing.
	Apart Check = "apart"
	// Small is for cash at the counter: up to an amount that the back office
	// set nobody looks at it, above it somebody does it before.
	Small Check = "small"
)

type Definition struct {
	Name Name
	Kind Kind
	// Text describes the action in plain English for the role matrix.
	Text string
	// Needs are views without which the action cannot be used, such as the
	// list of offices for the form of a user. Who has the action has them. The
	// view of the same record always comes with it.
	Needs []Name
	// Check is empty for nearly everything. A test holds the few others.
	Check Check
	// People is the least number of persons who must check it, when it is more
	// than one: a committee. No rule can go below it.
	People int
	// Votes says that each of them votes: one no does not end it, but as many
	// as would have been needed for the yes.
	Votes bool
	// Secret stands on the view of a record. Who does not have this view does
	// not even hear that such a record exists: not in the audit trail, and not
	// in the counts of requests. No starting role gets it by "everything".
	Secret bool
}

// Record is the first two parts, for example "ledger.journal_entry".
func (n Name) Record() string { return string(n[:strings.LastIndexByte(string(n), '.')]) }

// Module is the first part.
func (n Name) Module() string { return string(n[:strings.IndexByte(string(n), '.')]) }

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
	for _, d := range c.byName {
		for _, n := range d.Needs {
			if c.byName[n].Kind != View {
				return nil, fmt.Errorf("action %s: it needs %s, which is no view", d.Name, n)
			}
		}
	}
	return c, nil
}

// Views gives the views that come with an action.
func (c *Catalogue) Views(d Definition) []Name {
	list := slices.Clone(d.Needs)
	if own := Name(d.Name.Record() + ".view"); own != d.Name && c.byName[own].Kind == View {
		list = append(list, own)
	}
	return list
}

// Rows are the actions of the role matrix. The view of a record that can be
// changed has no row: who can change it sees it, and "see" is a level there.
func (c *Catalogue) Rows() []Definition {
	inRow := map[Name]bool{}
	for _, d := range c.byName {
		if d.Kind == Change || d.Kind == Money {
			inRow[Name(d.Name.Record()+".view")] = true
		}
	}
	return slices.DeleteFunc(c.All(), func(d Definition) bool { return d.Kind == Own || d.Kind == Guest || inRow[d.Name] })
}

// Secret gives the records whose existence is hidden, without those that
// somebody sees.
func (c *Catalogue) Secret(sees func(view Name) bool) []string {
	list := []string{}
	for _, d := range c.All() {
		if d.Secret && !sees(d.Name) {
			list = append(list, d.Name.Record())
		}
	}
	return list
}

// IsSecret says whether an action belongs to such a record.
func (c *Catalogue) IsSecret(name Name) bool { return c.byName[Name(name.Record()+".view")].Secret }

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
