// Package collections keeps what loan officers collect from groups and clients
// outside the office. The sheet of the officer is only a list; the teller who
// counts the cash is the second person, and only then everything is booked.
package collections

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
)

// Record is the name of a sheet in the audit trail.
const Record = "collections.sheet"

const (
	// mostClients on one sheet.
	mostClients = 300
	// mostDays: so old a sheet can be when it is written.
	mostDays = 7
)

func Actions() []action.Definition {
	see := []action.Name{"organisation.office.view"}
	return []action.Definition{
		{Name: "collections.sheet.view", Kind: action.View, Text: "See collection sheets", Needs: see},
		{Name: "collections.sheet.save", Kind: action.Change, Check: action.Apart, Text: "Write down what clients gave outside the office", Needs: append(see, "collections.sheet.view", "groups.group.view", "organisation.employee.view")},
		{Name: "collections.sheet.receive", Kind: action.Money, Check: action.Apart, Text: "Count and take in the cash of a collection sheet", Needs: append(see, "collections.sheet.view", "cash.counter.view")},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errOwn   = problem("own_sheet", "you wrote this sheet, so somebody else counts its cash")
	errOver  = problem("sheet_over", "this sheet is not open any more")
	errField = problem("sheet_field", "this sheet comes from the field app; correct it there")
	errThere = problem("sheet_there", "there is an open sheet for this day already; change that one")
	errCash  = httpapi.Wrong("cash", "cash_differs", "the cash is not what the sheet says; count again, or give the sheet back")
	errLarge = problem("too_many_clients", "these are more than 300 clients; make a sheet for each group")
)

type Module struct {
	Counter *counter.Module
	Groups  *groups.Module
	// Went hears when a sheet of the field app goes into another state.
	Went func(ctx context.Context, tx pgx.Tx, c change.Record, sheet uuid.UUID, state coreapi.CollectionState) error
}

// Join lets everything go along when two records of a client are joined.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE collections.line SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}
