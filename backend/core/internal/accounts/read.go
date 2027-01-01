package accounts

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// seen is an account as lists show it, with what a whole page needs more.
type seen struct {
	account
	money ledger.Held
	stops []stop
	terms products.AccountTerms
	term  *term
}

func (s seen) text(d decimal.Decimal) string {
	return d.StringFixed(int32(s.terms.Currency.Decimals()))
}

// usable is what the client can take out now.
func (s seen) usable() decimal.Decimal {
	if s.status != coreapi.AccountActive || stopped(s.stops, true) || s.term.runs() && !s.terms.Deposit.Withdrawals {
		return decimal.Zero
	}
	return decimal.Max(available(s.money.Balance, s.floor(s.terms), s.stops), decimal.Zero)
}

func look(ctx context.Context, q database.Querier, list []account, today day.Date) ([]seen, error) {
	ids := make([]uuid.UUID, len(list))
	for n, a := range list {
		ids[n] = a.id
	}
	money, err := ledger.Balances(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	open, err := stops(ctx, q, `WHERE account_id = ANY($1) AND ended_on IS NULL ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	agreed, err := termsNow(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out, known := make([]seen, len(list)), terms{}
	for n, a := range list {
		out[n] = seen{account: a, money: money[a.id]}
		if out[n].terms, err = known.of(ctx, q, a, today); err != nil {
			return nil, err
		}
		out[n].term = agreed[a.id]
		out[n].term.agree(&out[n].terms)
		for _, s := range open {
			if s.account == a.id {
				out[n].stops = append(out[n].stops, s)
			}
		}
	}
	return out, nil
}

func show(ctx context.Context, q database.Querier, list []seen) ([]coreapi.Account, error) {
	var who, places, staff []uuid.UUID
	for _, s := range list {
		if who, places = append(who, s.client), append(places, s.office); s.staff != nil {
			staff = append(staff, *s.staff)
		}
	}
	names, err := clients.Shorts(ctx, q, who)
	if err != nil {
		return nil, err
	}
	offices, err := organisation.OfficeNames(ctx, q, places)
	if err != nil {
		return nil, err
	}
	people, err := organisation.RecordNames(ctx, q, staff)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.Account, len(list))
	for n, s := range list {
		out[n] = coreapi.Account{Id: s.id, Kind: s.kind, Number: s.number, Client: short(s.client, names[s.client]), Office: coreapi.Named{Id: s.office, Name: offices[s.office]},
			Product: coreapi.Named{Id: s.product, Name: s.terms.Name}, Status: s.status, Blocked: stopped(s.stops, true), Currency: s.currency, Balance: s.text(s.money.Balance),
			Available: s.text(s.usable()), OpenedOn: s.openedOn, UsedOn: s.usedOn}
		if s.term != nil {
			out[n].EndsOn = s.term.until
		}
		if s.staff != nil {
			out[n].Staff = &coreapi.Named{Id: *s.staff, Name: people[*s.staff]}
		}
	}
	return out, nil
}

// List gives accounts, the newest first.
func List(ctx context.Context, q database.Querier, p coreapi.ListAccountsParams) (out coreapi.AccountList, err error) {
	out.Items = []coreapi.Account{}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices := reach.List(ctx)
	if p.Below != nil {
		chosen, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		offices = reach.Both(offices, chosen)
	}
	var parts []string
	var args []any
	and := func(sql string, v any) {
		args = append(args, v)
		parts = append(parts, strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args))))
	}
	if offices != nil {
		and(`a.office_id = ANY(?)`, offices)
	}
	if p.Kind != nil {
		and(`a.kind = ?`, *p.Kind)
	}
	if p.Status != nil {
		and(`a.status = ?`, *p.Status)
	}
	if p.Product != nil {
		and(`a.product_id = ?`, *p.Product)
	}
	if p.Client != nil {
		and(`(a.client_id = ? OR a.id IN (SELECT account_id FROM accounts.person WHERE client_id = ? AND until_on IS NULL))`, *p.Client)
	}
	if p.EndsBy != nil {
		and(`a.id IN (SELECT account_id FROM accounts.term WHERE status = 'open' AND until_on <= ?)`, *p.EndsBy)
	}
	if p.Staff != nil {
		if id, err := uuid.Parse(*p.Staff); err == nil {
			and(`a.staff_id = ?`, id)
		} else if *p.Staff == "nobody" {
			parts = append(parts, `a.staff_id IS NULL`)
		} else {
			return out, httpapi.Wrong("staff", "field_wrong", "this is not the number of a member of staff")
		}
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		accounts, who, err := Search(ctx, q, *p.Search, coreapi.NumberSavings)
		if err != nil {
			return out, err
		}
		args = append(args, accounts, who)
		parts = append(parts, `(a.id = ANY($`+strconv.Itoa(len(args)-1)+`) OR a.client_id = ANY($`+strconv.Itoa(len(args))+`))`)
	}
	if after != nil {
		and(`a.id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	where := ""
	if len(parts) > 0 {
		where = `WHERE ` + strings.Join(parts, ` AND `)
	}
	list, err := read(ctx, q, where+` ORDER BY a.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	all, err := look(ctx, q, list, today)
	if err != nil {
		return out, err
	}
	out.Items, err = show(ctx, q, all)
	return out, err
}

// Search finds accounts of a kind by their number, and clients by theirs or by
// a name.
func Search(ctx context.Context, q database.Querier, text string, kind coreapi.NumberKind) (accounts, who []uuid.UUID, err error) {
	accounts, who = []uuid.UUID{}, []uuid.UUID{}
	if strings.ContainsFunc(text, unicode.IsDigit) {
		found, err := numbers.Find(ctx, q, strings.TrimSpace(text))
		if err != nil {
			return nil, nil, err
		}
		for _, f := range found {
			switch f.Kind {
			case kind:
				accounts = append(accounts, f.Record)
			case coreapi.NumberClient, coreapi.NumberCompany:
				who = append(who, f.Record)
			}
		}
		return accounts, who, nil
	}
	who, err = clients.Named(ctx, q, text, 200)
	return accounts, who, err
}

func isInactive(a account, t products.AccountTerms, today day.Date) bool {
	return a.status == coreapi.AccountActive && t.Inactive > 0 && a.usedOn.DaysTo(today) >= t.Inactive
}

// Get gives one account.
func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.AccountFull, err error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, list[0].office); err != nil {
		return out, err
	}
	all, err := look(ctx, q, list, today)
	if err != nil {
		return out, err
	}
	shown, err := show(ctx, q, all)
	if err != nil {
		return out, err
	}
	s, t := all[0], all[0].terms
	out = coreapi.AccountFull{Account: shown[0], Version: s.version, Signing: s.signing, People: []coreapi.AccountPerson{}, Child: s.details.Child, ChildGrown: s.grown(t, today), Goal: s.details.Goal,
		Held: s.text(amounts(s.stops)), Overdraft: s.text(s.overdraft), Interest: s.text(decimal.Zero), Unclaimed: s.text(s.unclaimed), ActiveOn: s.activeOn, ClosedOn: s.closedOn, Reason: s.reason,
		Stops: []coreapi.AccountStop{}, Charges: []coreapi.AccountCharge{}, Waits: []coreapi.Waits{}, Inactive: isInactive(s.account, t, today)}
	if s.allAbove != nil {
		out.AllAbove = ptr(s.text(*s.allAbove))
	}
	people, err := peopleOf(ctx, q, id)
	if err != nil {
		return out, err
	}
	ids := make([]uuid.UUID, len(people))
	for n, p := range people {
		ids[n] = p.client
	}
	who, err := clients.Shorts(ctx, q, ids)
	if err != nil {
		return out, err
	}
	for _, p := range people {
		out.People = append(out.People, coreapi.AccountPerson{Client: short(p.client, who[p.client]), Role: p.role, FromOn: p.from})
	}
	if out.OldNumbers, err = numbers.Old(ctx, q, id); err != nil {
		return out, err
	}
	if out.OldNumbers == nil {
		out.OldNumbers = []string{}
	}
	var interest decimal.Decimal
	var through day.Date
	rows, err := q.Query(ctx, `SELECT booked, through FROM accounts.interest WHERE account_id = $1`, id)
	if err != nil {
		return out, err
	}
	if _, err := pgx.ForEachRow(rows, []any{&interest, &through}, func() error {
		out.Interest, out.InterestUntil = s.text(interest), ptr(through.Add(-1))
		return nil
	}); err != nil {
		return out, err
	}
	history, err := stops(ctx, q, `WHERE account_id = $1 ORDER BY ended_on IS NOT NULL, id DESC LIMIT 100`, id)
	if err != nil {
		return out, err
	}
	for _, x := range history {
		y := coreapi.AccountStop{Id: x.id, Source: x.source, What: x.what, Reason: x.reason, FromOn: x.from, UntilOn: x.until, EndedOn: x.ended, EndReason: x.endReason}
		if x.amount != nil {
			y.Amount = ptr(s.text(*x.amount))
		}
		out.Stops = append(out.Stops, y)
	}
	owed, err := dues(ctx, q, `WHERE account_id = $1 ORDER BY status = 'open' DESC, id DESC LIMIT 100`, id)
	if err != nil {
		return out, err
	}
	ids = ids[:0]
	for _, d := range owed {
		ids = append(ids, d.charge)
	}
	names, err := products.Names(ctx, q, ids)
	if err != nil {
		return out, err
	}
	for _, d := range owed {
		out.Charges = append(out.Charges, coreapi.AccountCharge{Id: d.id, Name: names[d.charge], DueOn: d.on, Amount: s.text(d.amount), Total: s.text(d.total), Status: coreapi.AccountChargeStatus(d.status), EndedOn: d.ended, Note: d.note})
	}
	out.Rules = coreapi.AccountRules{Rate: t.Rule.Bands[0].Rate.String(), Posted: string(t.Rule.Posted), BalanceLeast: s.text(t.BalanceLeast), Withdraw: coreapi.AccountRulesWithdraw(t.Type.Withdraw),
		FreeFrom: s.freeFrom(t), Charges: []coreapi.AccountRuleCharge{}}
	if t.OverdraftMost.IsPositive() {
		out.Rules.OverdraftMost = ptr(s.text(t.OverdraftMost))
	}
	if t.Type.BalanceMost.IsPositive() {
		out.Rules.BalanceMost = ptr(s.text(t.Type.BalanceMost))
	}
	if t.Type.Name != "" {
		out.Rules.Type = &t.Type.Name
	}
	for _, c := range t.Charges {
		out.Rules.Charges = append(out.Rules.Charges, coreapi.AccountRuleCharge{Id: c.ID, Name: c.Name, When: c.When})
	}
	return out, s.more(ctx, q, today, &out)
}

// Movements gives what came in and went out, the newest first.
func Movements(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListAccountMovementsParams) (out coreapi.MovementList, err error) {
	out.Items = []coreapi.Movement{}
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	a := list[0]
	if err := reach.Check(ctx, a.office); err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, a.currency)
	if err != nil {
		return out, err
	}
	places := int32(currency.Decimals())
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	// A key says when something was booked, so it leads to the right months.
	oldest := uuid.Nil
	if p.From != nil {
		oldest = since(*p.From)
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT m.id, m.entry_id, m.kind, m.amount, m.balance, m.business_date, m.value_on, m.part, m.other_id, m.payment_type, m.charge_id, m.receipt, m.reference, m.note, m.undoes,
			EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)
		FROM accounts.movement m WHERE m.account_id = $1 AND m.id >= $2 AND ($3::uuid IS NULL OR m.id < $3) AND ($4::date IS NULL OR m.business_date >= $4) AND ($5::date IS NULL OR m.business_date <= $5)
			AND ($6::text IS NULL OR m.kind = $6)
		ORDER BY m.id DESC LIMIT $7`, id, oldest, after, p.From, p.Until, p.Kind, limit+1)
	if err != nil {
		return out, err
	}
	type line struct {
		coreapi.Movement
		part               int
		other, way, charge *uuid.UUID
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l line, err error) {
		var amount decimal.Decimal
		var balance *decimal.Decimal
		if err := r.Scan(&l.Id, &l.EntryId, &l.Kind, &amount, &balance, &l.Date, &l.ValueOn, &l.part, &l.other, &l.way, &l.charge, &l.Receipt, &l.Reference, &l.Note, &l.Undoes, &l.Undone); err != nil {
			return l, err
		}
		if l.Amount = amount.StringFixed(places); balance != nil {
			l.Balance = ptr(balance.StringFixed(places))
		}
		outside := l.Kind == coreapi.MoveTransfer && l.other == nil && amount.IsNegative() // went to another bank
		l.MayUndo = !outside && !l.Undone && l.Undoes == nil && !a.over() && !l.Date.Before(today.Add(-lateDays)) && slices.Contains([]coreapi.MovementKind{coreapi.MoveDeposit, coreapi.MoveWithdrawal, coreapi.MoveTransfer, coreapi.MoveCharge}, l.Kind)
		return l, nil
	})
	if err != nil {
		return out, err
	}
	if len(lines) > limit {
		lines = lines[:limit]
		out.Next = listing.Cursor{ID: lines[limit-1].Id}.Text()
	}
	var others, charges []uuid.UUID
	for _, l := range lines {
		if l.other != nil {
			others = append(others, *l.other)
		}
		if l.charge != nil {
			charges = append(charges, *l.charge)
		}
	}
	known, err := numbersOf(ctx, q, others)
	if err != nil {
		return out, err
	}
	names, err := products.Names(ctx, q, charges)
	if err != nil {
		return out, err
	}
	types, err := organisation.PaymentTypes(ctx, q)
	if err != nil {
		return out, err
	}
	for _, l := range lines {
		m := l.Movement
		if m.Text = moveTexts[m.Kind]; l.charge != nil {
			if m.Text = names[*l.charge]; m.Kind == coreapi.MoveChargeTax {
				m.Text = "Tax: " + m.Text
			}
		}
		if l.other != nil {
			o := known[*l.other]
			m.Other = &o
			if m.Text = "Transfer to " + o.Name; !strings.HasPrefix(m.Amount, "-") {
				m.Text = "Transfer from " + o.Name
			}
		}
		if l.way != nil {
			if n := slices.IndexFunc(types, func(t coreapi.PaymentType) bool { return t.Id == *l.way }); n >= 0 {
				m.PaymentType = &coreapi.Named{Id: types[n].Id, Name: types[n].Name}
				m.Text += ", " + types[n].Name
			}
		}
		if m.Undoes != nil {
			m.Text = "Taken back: " + m.Text
		}
		out.Items = append(out.Items, m)
	}
	return out, nil
}

var moveTexts = map[coreapi.MovementKind]string{coreapi.MoveDeposit: "Deposit", coreapi.MoveWithdrawal: "Withdrawal", coreapi.MoveTransfer: "Transfer", coreapi.MoveInterest: "Interest", coreapi.MoveTax: "Tax on interest",
	coreapi.MoveOverdraft: "Interest on the overdraft", coreapi.MoveCharge: "Charge", coreapi.MoveChargeTax: "Tax on a charge", coreapi.MoveOpening: "Balance from the old system", coreapi.MoveUnclaimed: "Unclaimed money",
	coreapi.MoveShares: "Shares", coreapi.MoveDividend: "Dividend", coreapi.MoveLoan: "Loan", coreapi.MoveLoanPayment: "Loan payment", coreapi.MoveMoneyBack: "Money back"}

func numbersOf(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.AccountOther, error) {
	out := map[uuid.UUID]coreapi.AccountOther{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := read(ctx, q, `WHERE a.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	who := make([]uuid.UUID, len(list))
	for n, a := range list {
		who[n] = a.client
	}
	names, err := clients.Shorts(ctx, q, who)
	for _, a := range list {
		out[a.id] = coreapi.AccountOther{Id: a.id, Number: a.number, Name: names[a.client].Name}
	}
	return out, err
}

// Names gives the numbers of accounts, for people who read a request.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, number FROM accounts.account WHERE id = ANY($1)`, ids)
}
