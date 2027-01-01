package ledger

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// Start is the chart that a new institution begins with. A header stands
// before the accounts below it.
type Start struct {
	Accounts []struct {
		Code   string               `json:"code"`
		Name   string               `json:"name"`
		Kind   coreapi.LedgerKind   `json:"kind"`
		Header bool                 `json:"header"`
		Parent string               `json:"parent"`
		Tag    string               `json:"tag"`
		Manual coreapi.LedgerManual `json:"manual"`
		// CashFlow can be empty: then the kind decides.
		CashFlow *coreapi.LedgerCashFlow `json:"cash_flow"`
	} `json:"accounts"`
	// Activities names the code of the account of each activity.
	Activities map[Activity]string `json:"activities"`
}

func Install(ctx context.Context, tx pgx.Tx, date day.Date, s Start) error {
	c, err := change.OnServer(ctx, tx, "ledger.account.install", date, change.Installation)
	if err != nil {
		return err
	}
	keys := map[string]uuid.UUID{}
	for _, a := range s.Accounts {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		in := coreapi.LedgerAccountInput{Code: a.Code, Name: a.Name, Kind: a.Kind, Header: a.Header, Manual: a.Manual, Tag: &a.Tag, CashFlow: a.CashFlow, Status: coreapi.LedgerAccountInputStatusActive}
		if a.Parent != "" {
			parent, known := keys[a.Parent]
			if !known {
				return fmt.Errorf("start file: account %s comes before its header %s", a.Code, a.Parent)
			}
			in.ParentId = &parent
		}
		if a.Manual == "" {
			in.Manual = coreapi.LedgerManualNone
		}
		if _, err := SaveAccount(ctx, tx, c, id, in); err != nil {
			return fmt.Errorf("start file: account %s: %w", a.Code, err)
		}
		keys[a.Code] = id
	}
	for name := range s.Activities {
		if !slices.ContainsFunc(activities, func(a activity) bool { return a.name == name }) {
			return fmt.Errorf("start file: there is no activity %q", name)
		}
	}
	for _, a := range activities { // in this order, so every installation is alike
		code, chosen := s.Activities[a.name]
		if !chosen {
			continue
		}
		if _, err := SaveActivity(ctx, tx, c, string(a.name), coreapi.LedgerActivityInput{AccountId: keys[code]}); err != nil {
			return fmt.Errorf("start file: activity %s: %w", a.name, err)
		}
	}
	return nil
}
