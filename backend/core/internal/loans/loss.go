package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// Lose says what becomes of a loan that is not paid as agreed. To charge it
// off changes nothing for the client: only what is paid is income from then
// on. To write it off or to sell it takes it out of the books.
func (m *Module) Lose(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanLossInput) (int, error) {
	in.Buyer = text(in.Buyer)
	if err := record.Texts(map[string]*string{"reason": &in.Reason, "buyer": in.Buyer}); err != nil {
		return 0, err
	}
	l, err := running(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	s, err := l.state(c.BusinessDate)
	if err != nil {
		return 0, err
	}
	price := decimal.Zero
	switch {
	case in.What == coreapi.LoanSale:
		if in.Price == nil || in.Buyer == nil {
			return 0, httpapi.Wrong(map[bool]string{true: "price", false: "buyer"}[in.Price == nil], "field_missing", "this is needed")
		}
		if price, err = l.asked(*in.Price, "price"); err != nil {
			return 0, err
		}
		in.Reason = in.Reason + " (" + *in.Buyer + ")"
	case in.Price != nil || in.Buyer != nil:
		return 0, httpapi.Wrong("price", "field_wrong", "only a sale has a price and a buyer")
	}
	if err := files.Attach(ctx, tx, c, "files", AccountRecord, l.id, in.Files); err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, s.Left); err != nil {
		return 0, err
	}
	what := map[coreapi.LoanLossInputWhat]string{coreapi.ChargeOff: "Charged off", coreapi.Resume: "Counts as a good loan again", coreapi.WriteOff: "Written off", coreapi.LoanSale: "Sold"}[in.What]
	more := map[string]any{"principal lost": l.words(s.Left), "reason": in.Reason, "files": in.Files}
	if in.What == coreapi.ChargeOff || in.What == coreapi.Resume {
		if (in.What == coreapi.ChargeOff) == (l.chargedOff != nil) {
			return 0, httpapi.Wrong("what", "charged_off_same", "the loan is in this state already")
		}
		if l.chargedOff = nil; in.What == coreapi.ChargeOff {
			l.chargedOff = &c.BusinessDate
		}
		if err := l.adjust(ctx, tx, c, s, "loan.charge_off"); err != nil {
			return 0, err
		}
		delete(more, "principal lost")
		l.stands(s)
	} else {
		if l.toCome.IsPositive() {
			return 0, problem("parts_wait", "a part of this loan still comes; say first that it is not needed")
		}
		if err := l.lost(ctx, tx, c, s, in, price); err != nil {
			return 0, err
		}
		if price.IsPositive() {
			more["price"], more["buyer"] = l.words(price), *in.Buyer
		} else {
			more["the client still owes"] = l.words(l.claim)
		}
	}
	l.version++
	if err := write(ctx, tx, c, l); err != nil {
		return 0, err
	}
	return l.version, l.told(ctx, tx, c, what, more)
}

// lost takes a loan out of the books. What was income stays, what the client
// did not pay is the loss, and taxes that were paid are still owed to the
// state.
func (l *loan) lost(ctx context.Context, tx pgx.Tx, c change.Record, s calculation.State, in coreapi.LoanLossInput, price decimal.Decimal) error {
	now, err := l.target(s)
	if err != nil {
		return err
	}
	var gone calculation.Amounts
	gone.Principal, gone.Interest, gone.Fee, gone.Penalty = now[l.control].Neg(), now[l.books.Interest].Neg(), now[l.books.Fees].Neg(), now[l.books.Penalties].Neg()
	owed := s.Owed()
	l.claim = decimal.Max(owed.Total().Add(s.Left).Sub(owed.Principal).Add(s.Accrued).Sub(s.Held).Sub(s.Back), decimal.Zero)
	for _, id := range []uuid.UUID{l.control, l.books.Interest, l.books.Fees, l.books.Penalties, l.books.Overpayment} {
		delete(now, id)
	}
	diff := now.without(l.booked)
	loss := price
	for _, d := range diff {
		loss = loss.Sub(d)
	}
	var more []ledger.Line
	for _, x := range []struct {
		account uuid.UUID
		amount  decimal.Decimal
	}{{l.books.FundSource, price.Neg()}, {l.books.Losses, loss}} {
		if x.amount.IsZero() {
			continue
		}
		line, err := l.line(x.account, x.amount)
		if err != nil {
			return err
		}
		more = append(more, line)
	}
	v := movement{kind: coreapi.LoanLost, amount: loss.Abs(), Amounts: gone, note: in.Reason, books: diff}
	kind, fields := "loans.written_off", map[string]string{"amount": l.words(l.claim)}
	l.status = coreapi.LoanWrittenOff
	if in.What == coreapi.LoanSale {
		v.kind, v.amount, l.status, l.claim = coreapi.LoanWentToBuyer, price, coreapi.LoanSold, decimal.Zero
		kind, fields = "loans.sold", map[string]string{"buyer": *in.Buyer}
	}
	if v.entry, err = l.posts(ctx, tx, c, "loan.loss", in.Reason, more...)(diff); err != nil {
		return err
	}
	late, group := l.lateDays, l.groupDays
	l.stands(calculation.State{On: s.On})
	l.lateDays, l.groupDays = late, group // as it was when it was lost
	l.booked, l.closedOn, l.reason, l.well, l.automatic, l.monthly = now, &c.BusinessDate, &in.Reason, ptr(false), false, decimal.Zero
	if err := l.moved(ctx, tx, c, v); err != nil {
		return err
	}
	if err := ledger.CloseCustomer(ctx, tx, l.id); err != nil {
		return err
	}
	return l.tell(ctx, tx, kind, fields)
}

// Recover takes money for a loan that was written off. It is income then.
func (m *Module) Recover(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LoanRecoveryInput) (int, error) {
	in.Note = text(in.Note)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	l, err := holdLoan(ctx, tx, id, &in.Version)
	if err != nil {
		return 0, err
	}
	if l.status != coreapi.LoanWrittenOff {
		return 0, problem("not_written_off", "this loan is not written off")
	}
	amount, err := l.asked(in.Amount, "amount")
	if err != nil {
		return 0, err
	}
	if err := l.payer(ctx, tx, in.AccountId); err != nil {
		return 0, err
	}
	if err := worth(ctx, tx, c, l.currency, amount); err != nil {
		return 0, err
	}
	return m.recovers(ctx, tx, c, l, in.AccountId, amount, value2(in.Note), in.SignedBy, false)
}

// recovers books what a client paid from an account for a lost loan.
func (m *Module) recovers(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, account uuid.UUID, amount decimal.Decimal, note string, signed *[]uuid.UUID, agreed bool) (int, error) {
	income, err := l.owedStill(amount)
	if err != nil {
		return 0, err
	}
	done, err := m.Accounts.BookLoan(ctx, tx, c, accounts.ForLoan{Account: account, Money: amount.Neg(), Source: "loan.recovery", SourceID: l.id, Lines: []ledger.Line{income}, Signed: signed, Agreed: agreed, Ends: true, What: "loan payment", Note: note})
	if err != nil {
		return 0, onAccount(err, "account_id")
	}
	return l.version + 1, l.claims(ctx, tx, c, l.claim.Sub(amount), "Paid after it was written off", movement{entry: done.ID, account: &account, kind: coreapi.LoanRecovery, amount: amount, note: note})
}

// owedStill is the income from a payment of a loan that was written off.
func (l *loan) owedStill(amount decimal.Decimal) (ledger.Line, error) {
	if l.claim.LessThan(amount) {
		return ledger.Line{}, httpapi.Wrong("amount", "too_much", "the client still owes "+l.words(l.claim))
	}
	return l.line(l.books.Recovery, amount)
}

// unrecover takes such a payment back.
func (m *Module) unrecover(ctx context.Context, tx pgx.Tx, c change.Record, l *loan, which uuid.UUID, v movement, entry uuid.UUID, reason string, receipt *string) (now movement, err error) {
	now = movement{account: v.account, kind: coreapi.LoanUndone, amount: v.amount, note: reason, receipt: receipt, undoes: &which}
	if receipt != nil {
		b, err := ledger.Undo(ctx, tx, c, entry, reason)
		if err != nil {
			return now, err
		}
		now.entry = b.ID
	} else if now.entry, err = m.Accounts.TakeBackLoan(ctx, tx, c, entry, reason); err != nil {
		return now, err
	}
	if err := worth(ctx, tx, c, l.currency, v.amount); err != nil {
		return now, err
	}
	return now, l.claims(ctx, tx, c, l.claim.Add(v.amount), "Taken back", now)
}

func (l *loan) claims(ctx context.Context, tx pgx.Tx, c change.Record, claim decimal.Decimal, what string, v movement) error {
	l.claim = claim
	l.version++
	if err := write(ctx, tx, c, l); err != nil {
		return err
	}
	if err := l.moved(ctx, tx, c, v); err != nil {
		return err
	}
	return l.told(ctx, tx, c, what, map[string]any{"amount": l.words(v.amount), "the client still owes": l.words(l.claim), "note": v.note})
}
