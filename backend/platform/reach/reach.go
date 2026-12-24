// Package reach says for which offices the person who asks holds the right
// that is used. The check of the role matrix puts it into the context. Lists
// show only these offices, and the audit trail refuses a change outside them,
// so an operation that forgets to look still cannot go too far.
package reach

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"binascore.local/backend/platform/httpapi"
)

// Reach is where a right counts, and up to which amount.
type Reach struct {
	Everywhere bool
	Offices    []uuid.UUID
	// Exports: may take data out of the system.
	Exports bool
}

type key struct{}

func With(ctx context.Context, r Reach) context.Context { return context.WithValue(ctx, key{}, r) }

// Of gives the reach of who asks. Work of the system itself has none and is
// not limited.
func Of(ctx context.Context) (Reach, bool) {
	r, ok := ctx.Value(key{}).(Reach)
	return r, ok
}

// Covers says whether an office is in reach. No office stands for the whole
// institution.
func (r Reach) Covers(office uuid.UUID) bool {
	return r.Everywhere || office != uuid.Nil && slices.Contains(r.Offices, office)
}

// List gives the offices for the condition of a list: nothing for all of them.
func List(ctx context.Context) []uuid.UUID {
	r, ok := Of(ctx)
	switch {
	case ok && r.Everywhere:
		return nil
	case r.Offices == nil:
		return []uuid.UUID{} // no right that counts: no records
	}
	return r.Offices
}

// Both gives the offices that are in both lists. Nothing stands for all.
func Both(a, b []uuid.UUID) []uuid.UUID {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := []uuid.UUID{}
	for _, o := range a {
		if slices.Contains(b, o) {
			out = append(out, o)
		}
	}
	return out
}

var ErrOutside = httpapi.Problem{Status: http.StatusForbidden, Code: "outside_office", Message: "your right does not count for this office"}

// Also adds an office that did not exist when the right was read.
func Also(ctx context.Context, office uuid.UUID) context.Context {
	r, ok := Of(ctx)
	if !ok || r.Everywhere {
		return ctx
	}
	r.Offices = append(slices.Clone(r.Offices), office)
	return With(ctx, r)
}

// Without is for what follows from a change that was allowed, such as the
// user who is switched off together with the member of staff.
func Without(ctx context.Context) context.Context { return With(ctx, Reach{Everywhere: true}) }

// Check refuses a record of an office out of reach.
func Check(ctx context.Context, office uuid.UUID) error {
	if r, ok := Of(ctx); ok && !r.Covers(office) {
		return ErrOutside
	}
	return nil
}
