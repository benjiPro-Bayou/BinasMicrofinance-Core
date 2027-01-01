package aliases

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Extra is a number that pays into a real account.
type Extra struct {
	ID      uuid.UUID
	Number  string
	Account uuid.UUID
	Payer   string
	Name    *string
}

// noteMost is the longest text of a payment.
const noteMost = 300

// Who says who pays with it.
func (x Extra) Who() string {
	if x.Name != nil {
		return x.Payer + ", " + *x.Name
	}
	return x.Payer
}

// Note puts who paid in front of a text, for the statement of the account.
func (x Extra) Note(text *string) *string {
	note := x.Who()
	if text != nil && *text != "" {
		note += ": " + *text
	}
	if r := []rune(note); len(r) > noteMost {
		note = string(r[:noteMost])
	}
	return &note
}

func extraOf(ctx context.Context, q database.Querier, text string) (*Extra, error) {
	number := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
	var x Extra
	err := q.QueryRow(ctx, `SELECT id, number, account_id, payer, name FROM aliases.extra WHERE number = $1 AND active`, number).Scan(&x.ID, &x.Number, &x.Account, &x.Payer, &x.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &x, err
}

// Arrives finds the real account behind an extra number, for money that comes
// from outside.
func Arrives(ctx context.Context, q database.Querier, number string) (*Extra, error) {
	return extraOf(ctx, q, number)
}

// Paid counts a payment to an extra number.
func (x Extra) Paid(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, amount decimal.Decimal) error {
	_, err := tx.Exec(ctx, `INSERT INTO aliases.paid (entry_id, extra_id, amount, business_date) VALUES ($1, $2, $3, $4)`, entry, x.ID, amount, c.BusinessDate)
	return err
}

// Extra gives the extra number that was found, or nothing for an alias.
func (f Found) Extra(ctx context.Context, q database.Querier) (*Extra, error) {
	if f.extra == nil {
		return nil, nil
	}
	var x Extra
	return &x, q.QueryRow(ctx, `SELECT id, number, account_id, payer, name FROM aliases.extra WHERE id = $1`, *f.extra).Scan(&x.ID, &x.Number, &x.Account, &x.Payer, &x.Name)
}

func accountOf(ctx context.Context, q database.Querier, id uuid.UUID) (accounts.Brief, error) {
	all, err := accounts.Briefs(ctx, q, []uuid.UUID{id})
	if err != nil {
		return accounts.Brief{}, err
	}
	b, there := all[id]
	if !there {
		return b, record.NotFound
	}
	return b, reach.Check(ctx, b.Office)
}

// Extras gives the numbers of an account with what came in with each.
func Extras(ctx context.Context, q database.Querier, account uuid.UUID, p coreapi.ListExtraNumbersParams) (out coreapi.ExtraNumberList, err error) {
	b, err := accountOf(ctx, q, account)
	if err != nil {
		return out, err
	}
	out.Currency, out.Items = b.Currency, []coreapi.ExtraNumber{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	text := ""
	if p.Text != nil {
		text = strings.ToLower(strings.TrimSpace(*p.Text))
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `
		SELECT x.id, x.version, x.number, x.payer, x.name, x.active, s.times, s.paid::numeric, s.last_on
		FROM aliases.extra x CROSS JOIN LATERAL (SELECT count(*) AS times, coalesce(sum(amount), 0) AS paid, max(business_date) AS last_on FROM aliases.paid WHERE extra_id = x.id) s
		WHERE x.account_id = $1 AND ($2::uuid IS NULL OR x.id > $2) AND ($3 = '' OR x.number = replace($3, ' ', '') OR starts_with(lower(x.payer), $3) OR strpos(lower(x.name), $3) > 0) ORDER BY x.id LIMIT $4`, account, after, text, limit+1)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.ExtraNumber, err error) {
		var paid decimal.Decimal
		err = r.Scan(&x.Id, &x.Version, &x.Number, &x.Payer, &x.Name, &x.Active, &x.Times, &paid, &x.LastOn)
		x.Paid = paid.StringFixed(b.Places)
		return x, err
	})
	if err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, nil
}

// AddExtras gives an account of a company more numbers, one for each payer.
func AddExtras(ctx context.Context, tx pgx.Tx, c change.Record, account uuid.UUID, in coreapi.ExtraNumbersInput) error {
	b, err := accountOf(ctx, tx, account)
	if err != nil {
		return err
	}
	if b.Status != coreapi.AccountActive || b.Kind != coreapi.AccountSavings {
		return problem("account_not_active", "this is no savings account in use")
	}
	who, err := clients.Shorts(ctx, tx, []uuid.UUID{b.Client})
	if err != nil {
		return err
	}
	if who[b.Client].Kind != coreapi.ClientCompanyKind {
		return problem("extra_company", "only the account of a company can have extra numbers")
	}
	company, err := strconv.Atoi(strings.TrimLeft(strings.TrimFunc(who[b.Client].Number, func(r rune) bool { return !unicode.IsDigit(r) }), "0"))
	if err != nil {
		return problem("extra_company_number", "the number of this company has no running number")
	}
	seen := map[string]bool{}
	var wants []numbers.Want
	for n := range in.Payers {
		p := &in.Payers[n]
		if p.Name != nil && strings.TrimSpace(*p.Name) == "" {
			p.Name = nil
		}
		if err := record.Texts(map[string]*string{fmt.Sprintf("payers.%d.payer", n): &p.Payer, fmt.Sprintf("payers.%d.name", n): p.Name}); err != nil {
			return err
		}
		if key := strings.ToLower(p.Payer); seen[key] {
			return httpapi.Wrong(fmt.Sprintf("payers.%d.payer", n), "payer_twice", p.Payer+" is here twice")
		} else {
			seen[key] = true
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		wants = append(wants, numbers.Want{Kind: coreapi.NumberVirtual, Record: id, Company: company})
	}
	given, err := numbers.GiveMany(ctx, tx, c, wants)
	if err != nil {
		return err
	}
	for n, p := range in.Payers {
		_, err := tx.Exec(ctx, `INSERT INTO aliases.extra (id, number, account_id, office_id, payer, name, active, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, true, 1, $7)`, wants[n].Record, given[n], account, b.Office, p.Payer, p.Name, c.ID)
		if database.Constraint(err) == "extra_payer" {
			return httpapi.Wrong(fmt.Sprintf("payers.%d.payer", n), "payer_there", p.Payer+" has a number of this account already")
		}
		if err != nil {
			return err
		}
	}
	told := map[string]any{"name": b.Number, "client": who[b.Client].Name, "how many": len(given), "numbers": given[0], "first payer": in.Payers[0].Payer}
	if len(given) > 1 {
		told["numbers"] = given[0] + " to " + given[len(given)-1]
		told["last payer"] = in.Payers[len(given)-1].Payer
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: ExtraRecord, ID: account, Office: b.Office, New: told}); err != nil {
		return err
	}
	return events.Append(ctx, tx, c, ExtraRecord+".saved", 1, record.Event{ID: &account, Version: 1})
}

// SaveExtra changes the name, or switches a number off and on.
func SaveExtra(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ExtraNumberInput) (int, error) {
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		in.Name = nil
	}
	if err := record.Texts(map[string]*string{"name": in.Name}); err != nil {
		return 0, err
	}
	var office uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT office_id FROM aliases.extra WHERE id = $1 FOR UPDATE`, id).Scan(&office); errors.Is(err, pgx.ErrNoRows) {
		return 0, record.NotFound
	} else if err != nil {
		return 0, err
	}
	if err := reach.Check(ctx, office); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ExtraRecord, ID: id, Office: office}, in.Version, nil, func() (*map[string]any, error) {
		var number, payer string
		var name *string
		var active bool
		err := tx.QueryRow(ctx, `SELECT number, payer, name, active FROM aliases.extra WHERE id = $1`, id).Scan(&number, &payer, &name, &active)
		told := map[string]any{"name": number, "payer": payer, "active": active}
		if name != nil {
			told["name of the payer"] = *name
		}
		return &told, err
	}, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE aliases.extra SET name = $2, active = $3, change_id = $4, version = version + 1 WHERE id = $1 AND version = $5`, id, in.Name, in.Active, c.ID)
	})
}
