package field

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/collections"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// mostAtOnce are so many entries of one handing over; a sheet has 300 lines.
const mostAtOnce = 300

// held says what is in the hand of officers: what clients gave and no teller
// counted yet, less what was paid out from it.
func held(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.FieldCash, error) {
	rows, err := q.Query(ctx, `
		SELECT user_id, currency, sum(collected), sum(handed), sum(paid), sum(problems), min(since) FROM (
			SELECT user_id, office_id, currency, amount::numeric AS collected, CASE WHEN state = 'handed' THEN amount ELSE 0 END AS handed, 0::numeric AS paid, (problem IS NOT NULL)::integer AS problems, taken_at AS since
			FROM field.collection WHERE state IN ('held', 'handed')
			UNION ALL SELECT user_id, office_id, currency, 0, 0, amount, 0, NULL FROM field.payout WHERE NOT settled) x
		WHERE `+where+` GROUP BY user_id, currency ORDER BY user_id, currency`, args...)
	if err != nil {
		return nil, err
	}
	type row struct {
		user                    uuid.UUID
		currency                string
		collected, handed, paid decimal.Decimal
		problems                int
		since                   *time.Time
	}
	list, err := pgx.CollectRows(rows, func(x pgx.CollectableRow) (r row, err error) {
		return r, x.Scan(&r.user, &r.currency, &r.collected, &r.handed, &r.paid, &r.problems, &r.since)
	})
	if err != nil {
		return nil, err
	}
	var people []uuid.UUID
	for _, r := range list {
		people = append(people, r.user)
	}
	names, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	rule, err := Rule(ctx, q)
	if err != nil {
		return nil, err
	}
	most, err := decimal.NewFromString(rule.MostCash)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.FieldCash, len(list))
	for n, r := range list {
		text, err := texts(ctx, q, r.currency)
		if err != nil {
			return nil, err
		}
		holds := r.collected.Sub(r.paid)
		out[n] = coreapi.FieldCash{User: coreapi.Named{Id: r.user, Name: names[r.user]}, Currency: r.currency, Collected: text(r.collected), PaidOut: text(r.paid), Holds: text(holds), Handed: text(r.handed),
			Problems: r.problems, Since: r.since, Over: r.currency == rule.Currency && holds.GreaterThan(most)}
	}
	return out, nil
}

// Cash gives the officers of the own offices who hold cash.
func Cash(ctx context.Context, q database.Querier) (out coreapi.FieldCashList, err error) {
	out.Items, err = held(ctx, q, `($1::uuid[] IS NULL OR office_id = ANY($1))`, reach.List(ctx))
	return out, err
}

type collection struct {
	id, user, employee uuid.UUID
	office, phone      uuid.UUID
	number             int64 // of the phone
	receipt            int
	client             uuid.UUID
	loan, account      *uuid.UUID
	currency           string
	amount             decimal.Decimal
	paidBy, note       *string
	taken, came        time.Time
	problem, reason    *string
	state              coreapi.FieldCollectionState
	sheet              *uuid.UUID
	version            int
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]collection, error) {
	rows, err := q.Query(ctx, `SELECT c.id, c.user_id, c.employee_id, c.office_id, c.phone_id, p.number, c.receipt, c.client_id, c.loan_id, c.account_id, c.currency, c.amount, c.paid_by, c.note, c.taken_at, c.came_at, c.problem, c.reason, c.state, c.sheet_id, c.version
		FROM field.collection c JOIN field.phone p ON p.id = c.phone_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (r collection, err error) {
		return r, x.Scan(&r.id, &r.user, &r.employee, &r.office, &r.phone, &r.number, &r.receipt, &r.client, &r.loan, &r.account, &r.currency, &r.amount, &r.paidBy, &r.note, &r.taken, &r.came, &r.problem, &r.reason, &r.state, &r.sheet, &r.version)
	})
}

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*collection, error) {
	list, err := read(ctx, q, `WHERE c.id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], reach.Check(ctx, list[0].office)
}

func show(ctx context.Context, q database.Querier, list []collection) ([]coreapi.FieldCollection, error) {
	var people, who, lent, into []uuid.UUID
	for _, r := range list {
		people, who = append(people, r.user), append(who, r.client)
		if r.loan != nil {
			lent = append(lent, *r.loan)
		} else {
			into = append(into, *r.account)
		}
	}
	users, err := access.Names(ctx, q, people)
	if err != nil {
		return nil, err
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	numbers, err := loans.Numbers(ctx, q, lent)
	if err != nil {
		return nil, err
	}
	saved, err := accounts.Briefs(ctx, q, into)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.FieldCollection, len(list))
	for n, r := range list {
		text, err := texts(ctx, q, r.currency)
		if err != nil {
			return nil, err
		}
		x := coreapi.FieldCollection{Id: r.id, Receipt: receipt(r.number, r.receipt), User: coreapi.Named{Id: r.user, Name: users[r.user]}, Client: coreapi.Named{Id: r.client, Name: names[r.client]}, LoanId: r.loan, AccountId: r.account,
			Currency: r.currency, Amount: text(r.amount), PaidBy: r.paidBy, Note: r.note, TakenAt: r.taken, CameAt: r.came, Problem: r.problem, Reason: r.reason, State: r.state, SheetId: r.sheet, Version: r.version}
		if r.loan != nil {
			x.Number = numbers[*r.loan]
		} else {
			x.Number = saved[*r.account].Number
		}
		out[n] = x
	}
	return out, nil
}

// receipt is the number that stands on the paper of the client.
func receipt(phone int64, n int) string {
	return "F" + strconv.FormatInt(phone, 10) + "-" + strconv.Itoa(n)
}

// Collections gives what officers collected, the newest first. Without a right
// to see others, the caller asks for the own ones only.
func Collections(ctx context.Context, q database.Querier, user *uuid.UUID, p coreapi.ListFieldCollectionsParams) (out coreapi.FieldCollectionList, err error) {
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if user == nil {
		user = p.User
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, `WHERE ($1::uuid[] IS NULL OR c.office_id = ANY($1)) AND ($2::uuid IS NULL OR c.user_id = $2) AND ($3::text IS NULL OR c.state = $3) AND (NOT $4 OR c.problem IS NOT NULL) AND ($5::uuid IS NULL OR c.id < $5)
		ORDER BY c.id DESC LIMIT `+strconv.Itoa(limit+1), reach.List(ctx), user, p.State, p.Problem != nil && *p.Problem, after)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = show(ctx, q, list)
	return out, err
}

// kept is what the audit trail has of a collection.
func kept(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.FieldCollection, error) {
	r, err := one(reach.Without(ctx), q, id, "")
	if err != nil || r == nil {
		return nil, err
	}
	list, err := show(ctx, q, []collection{*r})
	if err != nil {
		return nil, err
	}
	return &list[0], nil
}

// fits says what is wrong with an entry, in words for the officer, or nothing.
func fits(ctx context.Context, q database.Querier, r collection) (*string, error) {
	no := func(text string) (*string, error) { return &text, nil }
	who := []uuid.UUID{r.client}
	step, err := cash.Step(ctx, q, r.currency)
	if err != nil {
		return nil, err
	}
	if step != nil && !r.amount.Mod(*step).IsZero() {
		return no("This amount cannot be paid with the coins and notes of " + r.currency)
	}
	if r.account != nil {
		saved, err := accounts.SavingsOf(ctx, q, who, r.currency)
		if err == nil && !slices.ContainsFunc(saved, func(b accounts.Brief) bool { return b.ID == *r.account }) {
			return no("This client has no such savings account in use")
		}
		return nil, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	lent, err := loans.CollectFrom(ctx, q, who, today, r.currency)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(lent, func(t loans.ToCollect) bool { return t.ID == *r.loan }) {
		return no("This client has no such loan that runs")
	}
	// Everything that is not booked yet for this loan counts together.
	var before decimal.Decimal
	if err := q.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM field.collection WHERE loan_id = $1 AND id <> $2 AND problem IS NULL AND state IN ('held', 'handed')`, *r.loan, r.id).Scan(&before); err != nil {
		return nil, err
	}
	_, err = loans.CanPay(reach.Without(ctx), q, *r.loan, r.amount.Add(before).String(), step)
	var why httpapi.Problem
	if errors.As(err, &why) {
		return no("The loan does not take this: " + why.Message)
	}
	return nil, err
}

// known says that the client and the loan or account exist at all. A phone
// has them from here, so anything else is no entry of an officer.
func known(ctx context.Context, q database.Querier, client uuid.UUID, loan, account *uuid.UUID) error {
	if (loan == nil) == (account == nil) {
		return httpapi.Wrong("loan_id", "field_missing", "choose a loan or an account")
	}
	if who, err := clients.Shorts(ctx, q, []uuid.UUID{client}); err != nil {
		return err
	} else if len(who) == 0 {
		return httpapi.Wrong("client_id", "not_found", "there is no such client")
	}
	if loan != nil {
		found, err := loans.Numbers(ctx, q, []uuid.UUID{*loan})
		if err == nil && len(found) == 0 {
			err = httpapi.Wrong("loan_id", "not_found", "there is no such loan")
		}
		return err
	}
	found, err := accounts.Briefs(ctx, q, []uuid.UUID{*account})
	if err == nil && len(found) == 0 {
		err = httpapi.Wrong("account_id", "not_found", "there is no such account")
	}
	return err
}

// Collect keeps what a client gave. The same entry again changes nothing, so
// a phone that heard no answer sends it once more.
func Collect(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FieldCollectionInput) (int, error) {
	me, employee, err := officer(ctx, tx)
	if err != nil {
		return 0, err
	}
	phone, _ := me.OnPhone()
	if phone == nil {
		return 0, errUnknown
	}
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"paid_by": in.PaidBy, "note": in.Note}); err != nil {
		return 0, err
	}
	if _, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency); err != nil {
		return 0, err
	}
	amount, err := amountOf(ctx, tx, "amount", in.Amount, in.Currency)
	if err != nil {
		return 0, err
	}
	// Entries of one officer follow each other, as the cash does.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('field ' || $1, 0))`, me.ID.String()); err != nil {
		return 0, err
	}
	there, err := one(reach.Without(ctx), tx, id, "")
	if err != nil {
		return 0, err
	}
	if there != nil {
		if there.user == me.ID && there.receipt == in.Receipt && there.phone == *phone {
			return there.version, record.Same
		}
		return 0, record.Changed
	}
	if err := known(ctx, tx, in.ClientId, in.LoanId, in.AccountId); err != nil {
		return 0, err
	}
	r := collection{id: id, client: in.ClientId, loan: in.LoanId, account: in.AccountId, currency: in.Currency, amount: amount}
	why, err := fits(ctx, tx, r)
	if err != nil {
		return 0, err
	}
	rules := map[string]error{"collection_receipt": httpapi.Wrong("receipt", "receipt_used", "this phone gave this receipt already"), "collection_pkey": record.Changed}
	return record.Save(ctx, tx, c, audit.Line{Record: recordCollection, ID: id, Office: me.Office}, 0, rules, func() (*coreapi.FieldCollection, error) { return kept(ctx, tx, id) }, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO field.collection (id, user_id, employee_id, office_id, phone_id, receipt, client_id, loan_id, account_id, currency, amount, paid_by, note, taken_at, problem, state, version, change_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, 'held', 1, $16)`,
			id, me.ID, employee, me.Office, phone, in.Receipt, in.ClientId, in.LoanId, in.AccountId, in.Currency, amount, in.PaidBy, in.Note, in.TakenAt, why, c.ID)
		return err
	})
}

// Correct changes an entry before its cash is handed over, or takes it away.
// A second person looks at it, because the client has a receipt.
func Correct(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FieldCorrection) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	r, err := one(ctx, tx, id, `FOR UPDATE OF c`)
	switch {
	case err != nil:
		return 0, err
	case r == nil:
		return 0, record.NotFound
	case r.version != in.Version:
		return 0, record.Changed
	case r.state != coreapi.FieldHeld:
		return 0, errOver
	}
	state := coreapi.FieldHeld
	if in.Cancel != nil && *in.Cancel {
		state, r.problem = coreapi.FieldCancelled, nil
	} else {
		if in.ClientId == nil || in.Amount == nil {
			return 0, httpapi.Wrong("client_id", "field_missing", "choose the client and the amount")
		}
		r.client, r.loan, r.account = *in.ClientId, in.LoanId, in.AccountId
		if r.amount, err = amountOf(ctx, tx, "amount", *in.Amount, r.currency); err != nil {
			return 0, err
		}
		if err := known(ctx, tx, r.client, r.loan, r.account); err != nil {
			return 0, err
		}
		why, err := fits(ctx, tx, *r)
		if err != nil {
			return 0, err
		}
		if why != nil {
			return 0, httpapi.Wrong("amount", "does_not_fit", *why)
		}
	}
	if err := moves(ctx, tx, c, r.currency, r.amount); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: recordCollection, ID: id, Office: r.office}, in.Version, nil, func() (*coreapi.FieldCollection, error) { return kept(ctx, tx, id) }, func() error {
		done, err := tx.Exec(ctx, `UPDATE field.collection SET client_id = $2, loan_id = $3, account_id = $4, amount = $5, problem = NULL, reason = $6, state = $7, version = version + 1, change_id = $8 WHERE id = $1 AND version = $9`,
			id, r.client, r.loan, r.account, r.amount, in.Reason, state, c.ID, in.Version)
		if err == nil && done.RowsAffected() == 0 {
			err = record.ErrVersion
		}
		return err
	})
}

func moves(ctx context.Context, tx pgx.Tx, c change.Record, code string, amount decimal.Decimal) error {
	return ledger.Moves(ctx, tx, c, code, amount)
}

// HandOver writes the collection sheet for the teller from everything that the
// officer holds and that fits. What does not fit stays until it is corrected.
func HandOver(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.FieldHandOver) (sheet uuid.UUID, err error) {
	me, employee, err := officer(ctx, tx)
	if err != nil {
		return sheet, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('field ' || $1, 0))`, me.ID.String()); err != nil {
		return sheet, err
	}
	list, err := read(ctx, tx, `WHERE c.user_id = $1 AND c.currency = $2 AND c.state IN ('held', 'handed') ORDER BY c.state DESC, c.id LIMIT `+strconv.Itoa(mostAtOnce)+` FOR UPDATE OF c`, me.ID, in.Currency)
	if err != nil {
		return sheet, err
	}
	form := coreapi.CollectionSheetInput{OfficerId: &employee, Currency: in.Currency, Came: []coreapi.CollectionCame{}}
	var ids []uuid.UUID
	sums, order := map[uuid.UUID]decimal.Decimal{}, []collection{}
	total := decimal.Zero
	for _, r := range list {
		why, err := fits(ctx, tx, r)
		if err != nil {
			return sheet, err
		}
		if why != nil || r.problem != nil {
			if r.problem == nil {
				if _, err := tx.Exec(ctx, `UPDATE field.collection SET problem = $2, state = 'held', sheet_id = NULL, version = version + 1, change_id = $3 WHERE id = $1`, r.id, why, c.ID); err != nil {
					return sheet, err
				}
			}
			continue
		}
		key := r.loan
		if key == nil {
			key = r.account
		}
		if _, there := sums[*key]; !there {
			order = append(order, r)
		}
		sums[*key], total = sums[*key].Add(r.amount), total.Add(r.amount)
		ids = append(ids, r.id)
	}
	if len(ids) == 0 {
		return sheet, errNothing
	}
	for _, r := range order {
		key := r.loan
		if key == nil {
			key = r.account
		}
		form.Lines = append(form.Lines, coreapi.CollectionLineInput{ClientId: r.client, LoanId: r.loan, AccountId: r.account, Amount: sums[*key].String()})
	}
	var out decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM field.payout WHERE user_id = $1 AND currency = $2 AND NOT settled`, me.ID, in.Currency).Scan(&out); err != nil {
		return sheet, err
	}
	if out.GreaterThan(total) {
		return sheet, errPaidOut
	}
	if sheet, err = collections.FromField(ctx, tx, c, form, out); err != nil {
		return sheet, err
	}
	if _, err := tx.Exec(ctx, `UPDATE field.payout SET sheet_id = $3 WHERE user_id = $1 AND currency = $2 AND NOT settled`, me.ID, in.Currency, sheet); err != nil {
		return sheet, err
	}
	_, err = tx.Exec(ctx, `UPDATE field.collection SET state = 'handed', sheet_id = $2, version = version + 1, change_id = $3 WHERE id = ANY($1)`, ids, sheet, c.ID)
	return sheet, err
}

// Went follows the sheet: the teller counted the cash, or the sheet is given
// up and the officer still holds it.
func Went(ctx context.Context, tx pgx.Tx, c change.Record, sheet uuid.UUID, state coreapi.CollectionState) error {
	switch state {
	case coreapi.CollectionReceived:
		if _, err := tx.Exec(ctx, `UPDATE field.payout SET settled = true WHERE sheet_id = $1`, sheet); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE field.collection SET state = 'booked', version = version + 1, change_id = $2 WHERE sheet_id = $1`, sheet, c.ID)
		return err
	case coreapi.CollectionEnded:
		if _, err := tx.Exec(ctx, `UPDATE field.payout SET sheet_id = NULL WHERE sheet_id = $1`, sheet); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE field.collection SET state = 'held', sheet_id = NULL, version = version + 1, change_id = $2 WHERE sheet_id = $1`, sheet, c.ID)
		return err
	}
	return nil
}

// PayOut books a withdrawal that the officer pays from collected cash. A second
// person agreed to it before. The teller gives the drawer's part later.
func (m *Module) PayOut(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FieldPayoutInput) (int, error) {
	me, _, err := officer(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	all, err := accounts.Briefs(ctx, tx, []uuid.UUID{in.AccountId})
	if err != nil {
		return 0, err
	}
	a, there := all[in.AccountId]
	if !there || a.Kind != coreapi.AccountSavings {
		return 0, httpapi.Wrong("account_id", "not_found", "there is no such savings account")
	}
	if err := reach.Check(ctx, a.Office); err != nil {
		return 0, err
	}
	amount, err := amountOf(ctx, tx, "amount", in.Amount, a.Currency)
	if err != nil {
		return 0, err
	}
	step, err := cash.Step(ctx, tx, a.Currency)
	if err != nil {
		return 0, err
	}
	if step != nil && !amount.Mod(*step).IsZero() {
		return 0, cash.NotPayable("amount", a.Currency, *step)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('field ' || $1, 0))`, me.ID.String()); err != nil {
		return 0, err
	}
	// Cash that is with the teller already cannot be paid out.
	var holds decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT sum(amount) FROM field.collection WHERE user_id = $1 AND currency = $2 AND state = 'held' AND problem IS NULL), 0) - coalesce((SELECT sum(amount) FROM field.payout WHERE user_id = $1 AND currency = $2 AND sheet_id IS NULL), 0)`,
		me.ID, a.Currency).Scan(&holds); err != nil {
		return 0, err
	}
	if amount.GreaterThan(holds) {
		return 0, errLess
	}
	if err := moves(ctx, tx, c, a.Currency, amount); err != nil {
		return 0, err
	}
	waits, err := ledger.AccountFor(ctx, tx, ledger.FieldPayouts)
	if err != nil {
		return 0, err
	}
	currency, err := organisation.Currency(ctx, tx, a.Currency)
	if err != nil {
		return 0, err
	}
	sum, err := money.FromDecimal(amount, currency)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO field.payout (id, user_id, office_id, client_id, account_id, currency, amount, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, me.ID, me.Office, a.Client, a.ID, a.Currency, amount, c.ID); err != nil {
		if database.Constraint(err) == "payout_pkey" {
			return 0, record.Changed
		}
		return 0, err
	}
	text := ""
	if in.Note != nil {
		text = *in.Note
	}
	if _, err := m.Accounts.Book(ctx, tx, c, accounts.Other{Account: a.ID, Kind: coreapi.MoveWithdrawal, Amount: amount.Neg(), Source: recordPayout, SourceID: id, Office: me.Office,
		Lines: []ledger.Line{{Office: me.Office, Account: waits, Credit: sum}}, Signed: in.SignedBy, What: "withdrawal", Note: text}); err != nil {
		return 0, err
	}
	return 1, audit.Changed(ctx, tx, c, audit.Line{Record: recordPayout, ID: id, Office: me.Office, New: map[string]any{"account": a.Number, "amount": amount.String(), "currency": a.Currency, "officer_id": me.ID}})
}
