package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/record"
)

// Charge adds a fee or a penalty that a person decided, for example the cost
// of a court. It is due today, and income in the way of the books of the loan.
func (m *Module) Charge(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanChargeInput) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if l.stopped != nil {
		return 0, problem("death_stopped", "the client died, so nothing is added to this loan")
	}
	amount, err := l.asked(in.Amount, "amount")
	if err != nil {
		return 0, err
	}
	before, err := l.state(c.BusinessDate)
	if err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return 0, err
	}
	move, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	of, what := calculation.OfFee, "Fee added by hand"
	if in.What == coreapi.LoanPenaltyByHand {
		of, what = calculation.OfPenalty, "Penalty added by hand"
	}
	if err := l.adds(ctx, tx, c, move, calculation.Event{Date: c.BusinessDate, Kind: calculation.Charge, Amount: amount, Of: of}); err != nil {
		return 0, err
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return 0, err
	}
	err = m.settles(ctx, tx, c, l, move, s, paidIn(before), movement{kind: coreapi.LoanCharge, amount: amount, note: in.Reason}, func(diff books) (uuid.UUID, error) {
		lines, err := l.lines(diff)
		if err != nil || len(lines) == 0 {
			return uuid.Nil, err
		}
		b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.charge", SourceID: l.id, Office: l.office, Comment: in.Reason, Lines: lines})
		return b.ID, err
	})
	if err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, what, map[string]any{"amount": l.words(amount), "reason": in.Reason})
}
