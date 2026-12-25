package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/matching"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/program"
)

func (a *App) ListMatchingSources(ctx context.Context, _ coreapi.ListMatchingSourcesRequestObject) (coreapi.ListMatchingSourcesResponseObject, error) {
	found, err := matching.Sources(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMatchingSources200JSONResponse(found), nil
}

func (a *App) GetMatchingSource(ctx context.Context, r coreapi.GetMatchingSourceRequestObject) (coreapi.GetMatchingSourceResponseObject, error) {
	found, err := matching.Source(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetMatchingSource200JSONResponse(found), nil
}

func (a *App) SaveMatchingSource(ctx context.Context, r coreapi.SaveMatchingSourceRequestObject) (coreapi.SaveMatchingSourceResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return matching.SaveSource(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMatchingSource200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) RunMatching(ctx context.Context, r coreapi.RunMatchingRequestObject) (coreapi.RunMatchingResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.MatchingRun, error) {
		return matching.Run(ctx, tx, c, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RunMatching200JSONResponse(done), nil
}

func (a *App) ListMatchingLines(ctx context.Context, r coreapi.ListMatchingLinesRequestObject) (coreapi.ListMatchingLinesResponseObject, error) {
	found, err := matching.Lines(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMatchingLines200JSONResponse(found), nil
}

func (a *App) GetMatchingLine(ctx context.Context, r coreapi.GetMatchingLineRequestObject) (coreapi.GetMatchingLineResponseObject, error) {
	found, err := matching.Line(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetMatchingLine200JSONResponse(found), nil
}

func (a *App) SaveMatchingLine(ctx context.Context, r coreapi.SaveMatchingLineRequestObject) (coreapi.SaveMatchingLineResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return matching.SaveLine(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMatchingLine200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) BookMatchingLine(ctx context.Context, r coreapi.BookMatchingLineRequestObject) (coreapi.BookMatchingLineResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerBooked, error) {
		return matching.Book(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BookMatchingLine200JSONResponse(done), nil
}

func (a *App) AddMatch(ctx context.Context, r coreapi.AddMatchRequestObject) (coreapi.AddMatchResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.MatchingMatchDone, error) {
		return matching.Tie(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddMatch200JSONResponse(done), nil
}

func (a *App) GetMatch(ctx context.Context, r coreapi.GetMatchRequestObject) (coreapi.GetMatchResponseObject, error) {
	found, err := matching.Match(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	by := &found.By
	if err := namePeople(ctx, current(ctx).Pool, []**string{&by}); err != nil {
		return nil, err
	}
	found.By = *by
	return coreapi.GetMatch200JSONResponse(found), nil
}

func (a *App) UndoMatch(ctx context.Context, r coreapi.UndoMatchRequestObject) (coreapi.UndoMatchResponseObject, error) {
	done, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return matching.Untie(ctx, tx, c, r.Id, r.Body.Comment)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UndoMatch200JSONResponse(done), nil
}

// statementFile reads what a bank, a mobile money company or a payment switch
// gives out.
func statementFile() imports.Kind {
	in := map[string]string{"source": "Account", "number": "Line", "date": "Date", "in": "Money in", "out": "Money out", "reference": "Reference", "description": "Description"}
	return imports.Kind{Name: "bank_statement", Text: "Statement of a bank or partner", Right: matching.LoadRight, Key: []string{"Account", "Line"},
		Columns: fixed(
			imports.Column{Name: "Account", Type: coreapi.ImportText, Must: true, Hint: "Name of the account, as it is written under Partner matching"},
			imports.Column{Name: "Line", Type: coreapi.ImportText, Must: true, Hint: "The number that the bank gives the line, once for each account"},
			imports.Column{Name: "Date", Type: coreapi.ImportDate, Must: true},
			imports.Column{Name: "Money in", Type: coreapi.ImportNumber, Hint: "Either this or money out"},
			imports.Column{Name: "Money out", Type: coreapi.ImportNumber},
			imports.Column{Name: "Balance", Type: coreapi.ImportNumber, Hint: "After this line"},
			imports.Column{Name: "Reference", Type: coreapi.ImportText, Hint: "Lines with the same reference and amount as in the books match by themselves"},
			imports.Column{Name: "Description", Type: coreapi.ImportText}),
		Add: func(ctx context.Context, tx pgx.Tx, _ *program.Institution, c change.Record, rows []imports.Row) (uuid.UUID, error) {
			r := rows[0]
			source, err := matching.ActiveSource(ctx, tx, r.Values["Account"])
			if err != nil {
				return uuid.Nil, inColumn(err, in)
			}
			row := matching.Row{Source: source, Number: r.Values["Line"], Date: dayOf(r, "Date"), In: amountOf(r, "Money in"), Out: amountOf(r, "Money out"),
				Reference: r.Text("Reference"), Description: r.Values["Description"]}
			if r.Text("Balance") != nil {
				balance := amountOf(r, "Balance")
				row.Balance = &balance
			}
			id, err := matching.AddRow(ctx, tx, c, row)
			return id, inColumn(err, in)
		},
		Sums: func(r imports.Row) map[string]decimal.Decimal {
			return map[string]decimal.Decimal{"Money in": amountOf(r, "Money in"), "Money out": amountOf(r, "Money out")}
		},
		Found: func(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
			n, in, out, err := matching.Found(ctx, q, a.Records)
			return n, map[string]decimal.Decimal{"Money in": in, "Money out": out}, err
		}}
}
