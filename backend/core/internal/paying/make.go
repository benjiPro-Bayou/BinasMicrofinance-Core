package paying

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
)

func (m *Module) does(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, channel coreapi.PayChannel, payer accounts.Brief, a asked, total string) (done made, err error) {
	in := a.In
	sent := func(p coreapi.PartnerPaymentMade, err error) (made, error) {
		return made{number: p.Reference, partner: &p.Id}, err
	}
	// The same as at the counter, in another channel.
	here := *m.Accounts
	here.Channel = channel
	moves := func(to uuid.UUID, note *string) (made, error) {
		b, err := here.Transfer(ctx, tx, c, payer.ID, coreapi.TransferInput{ToId: to, Amount: *in.Amount, Note: note})
		return made{number: value(b.Receipt), entry: &b.EntryId}, err
	}
	switch in.Kind {
	case clientapi.PayOwn:
		return moves(*in.ToAccountId, in.Note)
	case clientapi.PayPerson:
		f, err := aliases.Use(ctx, tx, k, c.Actor.ID, *in.FoundId)
		if err != nil {
			return done, err
		}
		if f.Bank != uuid.Nil {
			return sent(m.Payments.Send(ctx, tx, k, c, channel, payer, coreapi.PartnerPaymentInput{AccountId: payer.ID, AliasId: in.FoundId, Amount: *in.Amount, Note: in.Note, Total: total}))
		}
		extra, err := f.Extra(ctx, tx)
		if err != nil {
			return done, err
		}
		note := in.Note
		if extra != nil {
			note = extra.Note(note)
		}
		if done, err = moves(f.Account, note); err != nil || extra == nil {
			return done, err
		}
		amount, err := money.ParseDecimal(*in.Amount)
		if err != nil {
			return done, err
		}
		return done, extra.Paid(ctx, tx, c, *done.entry, amount)
	case clientapi.PayToBank:
		return sent(m.Payments.Send(ctx, tx, k, c, channel, payer, coreapi.PartnerPaymentInput{AccountId: payer.ID, BankId: in.BankId, Number: in.Number, CheckId: a.Check, Name: in.Name, Amount: *in.Amount, Note: in.Note, Total: total}))
	case clientapi.PayToBiller:
		if err := order(ctx, tx, c.Actor.ID, in); err != nil {
			return done, err
		}
		bill := coreapi.BillInput{AccountId: &payer.ID, PartnerId: *in.BillerId, Number: value(in.Number), FormId: in.FormId, CheckId: a.Check, Amount: *in.Amount, Note: in.Note, Total: total}
		if in.Values != nil {
			bill.Values = ptr(coreapi.FormValues(*in.Values))
		}
		return sent(m.Payments.SendBill(ctx, tx, k, c, channel, payer, bill))
	}
	// A loan of the client.
	entry, err := m.Loans.OwnPay(ctx, tx, c, c.Actor.ID, *in.LoanId, payer.ID, *in.Amount, in.Note)
	if err != nil {
		return done, err
	}
	done.entry = &entry
	done.number, err = numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberReceipt, Office: payer.Office})
	return done, err
}

func bankName(ctx context.Context, q database.Querier, id uuid.UUID) (string, error) {
	b, err := partners.Bank(ctx, q, id)
	return b.Name, err
}

func billerName(ctx context.Context, q database.Querier, id uuid.UUID) (string, error) {
	all, err := partners.Names(ctx, q, []uuid.UUID{id})
	return all[id], err
}

type row struct {
	id, account    uuid.UUID
	number         string
	partner, entry *uuid.UUID
	amount, total  decimal.Decimal
	asked
	receipt clientapi.Receipt
}

// receipts reads payments and says what became of each. Nothing is called paid
// before whoever got it said so.
func receipts(ctx context.Context, q database.Querier, k *personal.Keys, rest string, args ...any) ([]clientapi.Receipt, error) {
	found, err := q.Query(ctx, `SELECT id, account_id, kind, number, partner_payment_id, entry_id, currency, amount::numeric, total::numeric, sealed, business_date, made_at FROM paying.payment `+rest, args...)
	if err != nil {
		return nil, err
	}
	var sealed [][]byte
	var from, sent, entries []uuid.UUID
	list, err := pgx.CollectRows(found, func(r pgx.CollectableRow) (x row, err error) {
		var closed []byte
		p := &x.receipt
		err = r.Scan(&p.Id, &p.AccountId, &p.Kind, &p.Number, &x.partner, &x.entry, &p.Currency, &x.amount, &x.total, &closed, &p.Date, &p.At)
		sealed, from = append(sealed, closed), append(from, p.AccountId)
		if x.partner != nil {
			sent = append(sent, *x.partner)
		} else if x.entry != nil {
			entries = append(entries, *x.entry)
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	payer, err := accounts.Briefs(ctx, q, from)
	if err != nil {
		return nil, err
	}
	gone, err := payments.Some(ctx, q, sent)
	if err != nil {
		return nil, err
	}
	undone, err := accounts.Undone(ctx, q, entries)
	if err != nil {
		return nil, err
	}
	out := []clientapi.Receipt{}
	for n, x := range list {
		p := x.receipt
		a, err := unseal(ctx, k, paymentPlace, p.Id, sealed[n])
		if err != nil {
			return nil, err
		}
		b := payer[p.AccountId]
		text := func(d decimal.Decimal) string { return d.StringFixed(b.Places) }
		p.AccountNumber, p.Name, p.To, p.PlaceId, p.Note, p.Bill, p.Period = b.Number, a.Name, a.To, a.Place, a.In.Note, a.Reference, a.Period
		p.Amount, p.Fee, p.Total, p.Returned, p.State = text(x.amount), text(x.total.Sub(x.amount)), text(x.total), text(decimal.Zero), clientapi.PayDone
		if x.entry != nil && undone[*x.entry] {
			p.State, p.Returned = clientapi.PayReturned, p.Total
		}
		if x.partner != nil {
			if err := partnerSays(ctx, q, k, gone[*x.partner], &p); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func partnerSays(ctx context.Context, q database.Querier, k *personal.Keys, s coreapi.PartnerPayment, p *clientapi.Receipt) error {
	p.TheirReference = s.PartnerReference
	p.Fee = s.Cost.Fee
	fee, err := money.ParseDecimal(s.Cost.Total)
	if err != nil {
		return err
	}
	arrives, err := money.ParseDecimal(s.Cost.Arrives)
	if err != nil {
		return err
	}
	places := max(0, -fee.Exponent())
	p.Fee = fee.Sub(arrives).StringFixed(places)
	if s.Bill != nil {
		if err := payments.AddToken(ctx, q, k, &s); err != nil {
			return err
		}
		p.WantsCode, p.Code = s.Bill.WantsCode, s.Bill.Code
	}
	switch s.State {
	case coreapi.PayFailed:
		p.State, p.Returned, p.Why = clientapi.PayReturned, p.Total, s.Why
	case coreapi.PayPaid:
		back, err := money.ParseDecimal(s.Returned)
		if err != nil {
			return err
		}
		p.Returned = back.StringFixed(places)
		switch {
		case !back.LessThan(arrives):
			p.State = clientapi.PayReturned
		case p.WantsCode && p.Code == nil: // without its code it is of no use
			p.State = clientapi.PayChecking
		}
	default:
		p.State = clientapi.PayChecking
	}
	return nil
}
