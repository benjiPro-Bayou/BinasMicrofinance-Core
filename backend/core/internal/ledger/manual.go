package ledger

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// Book books what somebody entered by hand, freely or with a rule. It may be
// dated on any day that is still open for the office.
func Book(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.LedgerEntryInput) (coreapi.LedgerBooked, error) {
	var none coreapi.LedgerBooked
	e := Entry{Source: "manual.entry", Office: in.OfficeId, Date: c.BusinessDate, kind: manual, rule: in.RuleId}
	if in.Date != nil {
		e.Date = *in.Date
	}
	if c.BusinessDate.Before(e.Date) {
		return none, httpapi.Wrong("date", "entry_date_wrong", "choose the business date or a day before it that is not closed")
	}
	in.Reference, in.Comment = noEmpty(in.Reference), noEmpty(in.Comment)
	if err := record.Texts(map[string]*string{"reference": in.Reference, "comment": in.Comment}); err != nil {
		return none, err
	}
	name := "By hand"
	if in.Comment != nil {
		e.Comment, name = *in.Comment, *in.Comment
	}
	if in.Reference != nil {
		e.Reference, name = *in.Reference, *in.Reference
	}
	if in.RuleId != nil {
		r, err := followsRule(ctx, tx, in)
		if err != nil {
			return none, err
		}
		name = r.Name
	}
	if in.Payment != nil {
		types, err := organisation.PaymentTypes(ctx, tx)
		if err != nil {
			return none, err
		}
		if !slices.ContainsFunc(types, func(t coreapi.PaymentType) bool {
			return t.Id == in.Payment.PaymentTypeId && t.Status == coreapi.PaymentTypeStatusActive
		}) {
			return none, httpapi.Wrong("payment", "not_found", "this payment type does not exist")
		}
		e.payment = in.Payment
	}
	return byHand(ctx, tx, c, e, name, in.Currency, in.Debit, in.Credit, func(a coreapi.LedgerAccount, side string) error {
		if !takes(a, side) {
			return problem(http.StatusUnprocessableEntity, "account_not_manual", "this account does not take this side by hand")
		}
		return nil
	})
}

// followsRule checks the accounts against the rule that somebody chose.
func followsRule(ctx context.Context, tx pgx.Tx, in coreapi.LedgerEntryInput) (*coreapi.LedgerRule, error) {
	r, err := rule(ctx, tx, *in.RuleId)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Status != coreapi.LedgerRuleStatusActive {
		return nil, httpapi.Wrong("rule_id", "not_found", "this rule does not exist or is switched off")
	}
	if r.Office != nil {
		above, err := organisation.OfficesAbove(ctx, tx, in.OfficeId)
		if err != nil {
			return nil, err
		}
		if in.OfficeId != r.Office.Id && !slices.Contains(above, r.Office.Id) {
			return nil, httpapi.Wrong("office_id", "rule_office", "this rule is for another office")
		}
	}
	all, err := Accounts(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, s := range []struct {
		field string
		parts []coreapi.LedgerPart
		side  coreapi.LedgerRuleSide
	}{{"debit", in.Debit, r.Debit}, {"credit", in.Credit, r.Credit}} {
		if len(s.parts) > 1 && !s.side.Many {
			return nil, httpapi.Wrong(s.field, "rule_one_line", "this rule has one line on this side")
		}
		for n, p := range s.parts {
			if !slices.ContainsFunc(all, func(a coreapi.LedgerAccount) bool {
				return a.Id == p.AccountId && (slices.Contains(s.side.Accounts, a.Id) || s.side.Tag != nil && a.Tag != nil && *a.Tag == *s.side.Tag)
			}) {
				return nil, httpapi.Wrong(s.field+"."+strconv.Itoa(n)+".account_id", "rule_account", "this rule does not have this account")
			}
		}
	}
	return r, nil
}

// Open books the balances of the old system for one office and one currency.
func Open(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.LedgerOpeningInput) (coreapi.LedgerBooked, error) {
	var none coreapi.LedgerBooked
	if c.BusinessDate.Before(in.Date) {
		return none, httpapi.Wrong("date", "date_later", "the opening date is not after the business date")
	}
	if err := lock(ctx, tx); err != nil {
		return none, err
	}
	var there bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM ledger.entry e JOIN ledger.line l ON l.entry_id = e.id AND l.currency = $2
			WHERE e.office_id = $1 AND e.kind = 'opening' AND NOT EXISTS (SELECT FROM ledger.reversal r WHERE r.entry_id = e.id))`, in.OfficeId, in.Currency).Scan(&there); err != nil {
		return none, err
	}
	if there {
		return none, problem(http.StatusConflict, "opening_there", "this office has opening balances in this currency; reverse them first")
	}
	aside, err := chosen(ctx, tx, Suspense)
	if err != nil {
		return none, err
	}
	return byHand(ctx, tx, c, Entry{Source: "opening.balance", Office: in.OfficeId, Date: in.Date, kind: opening}, "Opening balances", in.Currency, in.Debit, in.Credit,
		func(a coreapi.LedgerAccount, _ string) error {
			if a.Header || a.Status != coreapi.LedgerAccountStatusActive {
				return problem(http.StatusUnprocessableEntity, "account_header", "choose an active account that is no header")
			}
			if a.Id == aside {
				return problem(http.StatusUnprocessableEntity, "opening_suspense", "put each amount that is not matched yet in on its own, with an owner; here use the account for opening balances")
			}
			return nil
		})
}

func byHand(ctx context.Context, tx pgx.Tx, c change.Record, e Entry, name, code string, debit, credit []coreapi.LedgerPart,
	may func(a coreapi.LedgerAccount, side string) error) (coreapi.LedgerBooked, error) {

	var none coreapi.LedgerBooked
	if err := organisation.OpenOffice(ctx, tx, "office_id", e.Office); err != nil {
		return none, err
	}
	currency, err := organisation.ActiveCurrency(ctx, tx, "currency", code)
	if err != nil {
		return none, err
	}
	all, err := Accounts(ctx, tx)
	if err != nil {
		return none, err
	}
	sum := map[string]decimal.Decimal{}
	told := map[string][]string{"debit": {}, "credit": {}}
	for _, s := range []struct {
		side  string
		parts []coreapi.LedgerPart
	}{{"debit", debit}, {"credit", credit}} {
		for n, p := range s.parts {
			at := s.side + "." + strconv.Itoa(n) + "."
			i := slices.IndexFunc(all, func(a coreapi.LedgerAccount) bool { return a.Id == p.AccountId })
			if i < 0 {
				return none, httpapi.Wrong(at+"account_id", "not_found", "this account does not exist")
			}
			if err := may(all[i], s.side); err != nil {
				p, _ := err.(httpapi.Problem)
				p.Field = at + "account_id"
				return none, p
			}
			amount, err := money.Parse(p.Amount, currency)
			if err != nil || !amount.IsPositive() {
				return none, httpapi.Wrong(at+"amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
			}
			l := Line{Office: e.Office, Account: p.AccountId}
			if s.side == "debit" {
				l.Debit = amount
			} else {
				l.Credit = amount
			}
			e.Lines = append(e.Lines, l)
			sum[s.side] = sum[s.side].Add(amount.Decimal())
			told[s.side] = append(told[s.side], p.AccountId.String()+" "+amount.String())
		}
	}
	if len(e.Lines) == 0 || !sum["debit"].Equal(sum["credit"]) {
		return none, byConstraint["entry_balanced"]
	}
	if err := moves(ctx, tx, c, code, sum["debit"]); err != nil {
		return none, err
	}
	b, err := Post(ctx, tx, c, e)
	if err != nil {
		return none, err
	}
	values := map[string]any{"name": name, "date": e.Date, "currency": code, "total": sum["debit"].StringFixed(int32(currency.Decimals())), "debit": told["debit"], "credit": told["credit"],
		"reference": e.Reference, "comment": e.Comment}
	if e.payment != nil {
		values["payment"] = e.payment
	}
	return coreapi.LedgerBooked{Id: b.ID, Number: b.Number}, audit.Changed(ctx, tx, c, audit.Line{Record: "ledger.entry", ID: b.ID, Office: e.Office, New: values})
}

// moves tells the rules for checkers how much this is. There is no rate for
// other currencies yet (piece 5A), so they count as the largest amount.
func moves(ctx context.Context, q database.Querier, c change.Record, currency string, amount decimal.Decimal) error {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return err
	}
	if i.GroupCurrency != currency {
		amount = change.Unvalued
	}
	c.Moves(amount)
	return nil
}

// Reverse books the opposite of an entry, on the business date of today. What
// another module booked is undone there, because more than the ledger changed.
func Reverse(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LedgerReversalInput) (coreapi.LedgerBooked, error) {
	var none coreapi.LedgerBooked
	if err := record.Texts(map[string]*string{"comment": &in.Comment}); err != nil {
		return none, err
	}
	old, err := entries(ctx, tx, `e.id = $1`, id)
	if err != nil {
		return none, err
	}
	if len(old) == 0 {
		return none, record.NotFound
	}
	o := old[0]
	if o.Kind != coreapi.LedgerEntryKindManual && o.Kind != coreapi.LedgerEntryKindOpening {
		return none, problem(http.StatusConflict, "not_by_hand", "only an entry that was booked by hand is reversed here")
	}
	if o.ReversedBy != nil {
		return none, byConstraint["reversed_once"]
	}
	e := Entry{Source: "manual.reversal", SourceID: id, Office: o.Office.Id, Comment: in.Comment, kind: reversal}
	total := decimal.Zero
	told := map[coreapi.LedgerLineSide][]string{}
	for _, l := range o.Lines {
		currency, err := organisation.Currency(ctx, tx, l.Currency)
		if err != nil {
			return none, err
		}
		amount, err := money.Parse(l.Amount, currency)
		if err != nil {
			return none, err
		}
		n, side := Line{Office: l.Office.Id, Account: l.Account.Id}, coreapi.LedgerLineSideCredit
		if l.Side == coreapi.LedgerLineSideDebit {
			n.Credit = amount
			total = total.Add(amount.Decimal())
		} else {
			n.Debit, side = amount, coreapi.LedgerLineSideDebit
		}
		told[side] = append(told[side], l.Account.Id.String()+" "+l.Amount)
		e.Lines = append(e.Lines, n)
	}
	if err := moves(ctx, tx, c, o.Lines[0].Currency, total); err != nil {
		return none, err
	}
	b, err := Post(ctx, tx, c, e)
	if err != nil {
		return none, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ledger.reversal (entry_id, reversed_by) VALUES ($1, $2)`, id, b.ID); err != nil {
		return none, inWords(err)
	}
	return coreapi.LedgerBooked{Id: b.ID, Number: b.Number}, audit.Changed(ctx, tx, c, audit.Line{Record: "ledger.entry", ID: b.ID, Office: e.Office, New: map[string]any{
		"name": "Reversal of entry " + strconv.FormatInt(o.Number, 10), "reverses": o.Number, "date": c.BusinessDate, "currency": o.Lines[0].Currency,
		"debit": told[coreapi.LedgerLineSideDebit], "credit": told[coreapi.LedgerLineSideCredit], "comment": in.Comment}})
}
