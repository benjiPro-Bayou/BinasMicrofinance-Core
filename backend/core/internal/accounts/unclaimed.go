package accounts

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	HandoverRecord      = "accounts.handover"
	UnclaimedRuleRecord = "accounts.unclaimed_rule"

	// atOnce accounts go with one payment, so that the change stays short.
	atOnce = 1000
	// noticeDays pass between the last warning and the day on which money is
	// moved away, or half of the time between both steps if that is less.
	noticeDays = 90
)

// warnBefore is how long before its money is moved away the client is warned.
func warnBefore(t products.AccountTerms) int { return min(noticeDays, (t.Unclaimed-t.Dormant)/2) }

// Unused gives the accounts of a product for which nobody came for so long
// that the client is warned or the next step is due.
func Unused(ctx context.Context, tx pgx.Tx, date day.Date, product, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	t, _, err := products.TermsOf(ctx, tx, product, date)
	if err != nil {
		return nil, err
	}
	return ids(ctx, tx, `
		SELECT id FROM accounts.account WHERE product_id = $1 AND id > $2 AND (
			status = 'active' AND used_on <= $3 AND (used_on <= $4 OR warned_on IS NULL OR warned_on < used_on + $6::integer)
			OR status = 'dormant' AND used_on <= $5 AND (warned_on IS NULL OR warned_on < used_on + $7::integer OR used_on <= $8 AND warned_on <= $9))
		ORDER BY id LIMIT $10`,
		product, after, date.Add(-t.Inactive), date.Add(-t.Dormant), date.Add(warnBefore(t)-t.Unclaimed), t.Inactive, t.Unclaimed-warnBefore(t), date.Add(-t.Unclaimed), date.Add(-warnBefore(t)), limit)
}

// Rest warns the clients of accounts that nobody uses, marks the accounts, and
// in the end moves their money to the unclaimed money. Money moves only after
// a warning.
func Rest(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		h := all[id]
		unused, away := h.usedOn.DaysTo(c.BusinessDate), h.usedOn.Add(h.terms.Unclaimed)
		wait := warnBefore(h.terms)
		soon := !c.BusinessDate.Before(away.Add(-wait))
		if h.status == coreapi.AccountActive && unused >= h.terms.Dormant {
			h.status = coreapi.AccountDormant
			if _, err := h.save(ctx, tx, c, nil); err != nil {
				return err
			}
			if !soon {
				if err := h.warn(ctx, tx, c, "accounts.dormant", away); err != nil {
					return err
				}
				continue
			}
		}
		switch {
		case h.status == coreapi.AccountActive:
			err = h.warn(ctx, tx, c, "accounts.unused", h.usedOn.Add(h.terms.Dormant))
		case h.warnedOn == nil || h.warnedOn.Before(away.Add(-wait)):
			if soonest := c.BusinessDate.Add(wait); away.Before(soonest) {
				away = soonest
			}
			err = h.warn(ctx, tx, c, "accounts.unclaimed_soon", away)
		default:
			err = h.putAway(ctx, tx, c)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// warn tells the client once for each step. An empty account needs no message.
func (h *held) warn(ctx context.Context, tx pgx.Tx, c change.Record, kind string, until day.Date) error {
	if _, err := tx.Exec(ctx, `UPDATE accounts.account SET warned_on = $2 WHERE id = $1`, h.id, c.BusinessDate); err != nil || !h.Balance.IsPositive() {
		return err
	}
	return h.tells(ctx, tx, kind, map[string]string{"amount": h.money(h.Balance), "since": h.usedOn.String(), "until": until.String()})
}

func (h *held) putAway(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if len(h.stops) > 0 || !h.Balance.IsPositive() || h.terms.Books.Unclaimed == uuid.Nil {
		return nil
	}
	if err := h.settleInterest(ctx, tx, c, false); err != nil {
		return err
	}
	all := h.Balance
	h.terms.BalanceLeast = decimal.Zero
	b := booking{source: "accounts.unclaimed", about: h.id, office: h.office}
	b.move(move{h: h, kind: coreapi.MoveUnclaimed, amount: all.Neg()})
	b.put(h.terms.Currency, h.office, h.terms.Books.Unclaimed, all)
	if _, err := b.book(ctx, tx, c); err != nil {
		return err
	}
	h.status, h.unclaimed = coreapi.AccountUnclaimed, all
	_, err := h.save(ctx, tx, c, func() error {
		_, err := tx.Exec(ctx, `DELETE FROM accounts.interest WHERE account_id = $1`, h.id)
		return err
	})
	return err
}

// shown checks the ID with which somebody wakes an account up: a valid paper of
// an owner or of somebody who signs. The answer is the type of the paper.
func (h *held) shown(ctx context.Context, tx pgx.Tx, today day.Date, in coreapi.AccountStatusInput) (string, error) {
	if in.PaperId == nil {
		return "", httpapi.Wrong("paper_id", "field_missing", "choose the ID paper that the client showed")
	}
	if in.Seen == nil || !*in.Seen {
		return "", httpapi.Wrong("seen", "identity_missing", "compare the person with the photo first")
	}
	owner, kind, err := clients.Identity(ctx, tx, *in.PaperId, today)
	if err != nil {
		return "", err
	}
	people, err := peopleOf(ctx, tx, h.id)
	if err != nil {
		return "", err
	}
	if owner != h.client && !slices.ContainsFunc(people, func(p person) bool { return p.client == owner }) {
		return "", httpapi.Wrong("paper_id", "paper_unknown", "this is no valid ID paper of an owner or of somebody who signs")
	}
	return kind, nil
}

// UnclaimedRule says when money goes to the authority. The numbers are samples
// until the institution sets its own.
func UnclaimedRule(ctx context.Context, q database.Querier) (coreapi.UnclaimedRule, error) {
	r := coreapi.UnclaimedRule{Authority: "National Bank", Years: 15, Days: 90}
	err := q.QueryRow(ctx, `SELECT authority, years, days, version FROM accounts.unclaimed_rule`).Scan(&r.Authority, &r.Years, &r.Days, &r.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return r, err
}

func SaveUnclaimedRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.UnclaimedRule) (int, error) {
	if err := record.Texts(map[string]*string{"authority": &in.Authority}); err != nil {
		return 0, err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: UnclaimedRuleRecord, Office: top}, in.Version, map[string]error{"unclaimed_rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, err := UnclaimedRule(ctx, tx)
		if err != nil || r.Version == 0 {
			return nil, err
		}
		return &map[string]any{"name": "Unclaimed money for the authority", "authority": r.Authority, "years": r.Years, "days": r.Days}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO accounts.unclaimed_rule (authority, years, days, change_id, version) VALUES ($1, $2, $3, $4, $5 + 1)`,
			`UPDATE accounts.unclaimed_rule SET authority = $1, years = $2, days = $3, change_id = $4, version = version + 1 WHERE version = $5`, in.Authority, in.Years, in.Days, c.ID)
	})
}

// ready are the accounts that were old enough when the notice was published.
// What a court or the compliance office stopped stays.
const ready = ` a.status = 'unclaimed' AND a.unclaimed > 0 AND a.currency = $1 AND a.used_on <= $2 AND NOT EXISTS (SELECT FROM accounts.stop s WHERE s.account_id = a.id AND s.ended_on IS NULL)`

// Unclaimed gives the figures of money that nobody came for, and the accounts
// for the next payment or those of an old one.
func Unclaimed(ctx context.Context, q database.Querier, p coreapi.GetUnclaimedMoneyParams) (out coreapi.UnclaimedMoney, err error) {
	currency, err := organisation.Currency(ctx, q, p.Currency)
	if err != nil {
		return out, err
	}
	rule, err := UnclaimedRule(ctx, q)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	published := today
	if p.PublishedOn != nil {
		published = *p.PublishedOn
	}
	out = coreapi.UnclaimedMoney{Today: today, Currency: p.Currency, PublishedOn: published, MayFrom: published.Add(rule.Days), Items: []coreapi.UnclaimedAccount{}}
	old, offices := published.AddMonths(-12*rule.Years), reach.List(ctx)
	places := int32(currency.Decimals())
	var all, next decimal.Decimal
	if err = q.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM accounts.account a WHERE a.kind = 'savings' AND a.status = 'dormant' AND a.currency = $1 AND ($3::uuid[] IS NULL OR a.office_id = ANY($3))),
			(SELECT count(*) FROM accounts.account a WHERE a.status = 'unclaimed' AND a.currency = $1 AND ($3::uuid[] IS NULL OR a.office_id = ANY($3))),
			(SELECT coalesce(sum(a.unclaimed), 0) FROM accounts.account a WHERE a.status = 'unclaimed' AND a.currency = $1 AND ($3::uuid[] IS NULL OR a.office_id = ANY($3))),
			count(*), coalesce(sum(r.unclaimed), 0)
		FROM (SELECT a.unclaimed FROM accounts.account a WHERE`+ready+` AND ($3::uuid[] IS NULL OR a.office_id = ANY($3)) ORDER BY a.used_on, a.id LIMIT $4) r`,
		p.Currency, old, offices, atOnce).Scan(&out.Dormant, &out.Unclaimed, &all, &out.Ready, &next); err != nil {
		return out, err
	}
	out.UnclaimedAmount, out.ReadyAmount = all.StringFixed(places), next.StringFixed(places)

	since, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	where, args := `WHERE`+ready, []any{p.Currency, old}
	if p.Handover != nil {
		where, args = `WHERE a.currency = $1 AND a.used_on <= $2 AND a.handover_id = $6`, []any{p.Currency, today}
	}
	var from *string
	if after != nil {
		from = &since
	}
	args = append(args, offices, after, from, p.Handover)
	list, err := read(ctx, q, where+` AND ($3::uuid[] IS NULL OR a.office_id = ANY($3)) AND ($4::uuid IS NULL OR (a.used_on, a.id) > ($5::date, $4)) AND ($6::uuid IS NULL OR a.handover_id = $6) ORDER BY a.used_on, a.id LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		last := list[limit-1]
		out.Next = listing.Cursor{Sort: last.usedOn.String(), ID: last.id}.Text()
	}
	looked, err := look(ctx, q, list, today)
	if err != nil {
		return out, err
	}
	items, err := show(ctx, q, looked)
	if err != nil {
		return out, err
	}
	for n, a := range items {
		out.Items = append(out.Items, coreapi.UnclaimedAccount{Account: a, Unclaimed: list[n].unclaimed.StringFixed(places)})
	}
	return out, nil
}

func Handovers(ctx context.Context, q database.Querier, p coreapi.ListHandoversParams) (out coreapi.HandoverList, err error) {
	out.Items = []coreapi.Handover{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `SELECT id, handed_on, published_on, currency, amount, accounts, authority, reference FROM accounts.handover WHERE $1::uuid IS NULL OR id < $1 ORDER BY id DESC LIMIT $2`, after, limit+1)
	if err != nil {
		return out, err
	}
	if out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (h coreapi.Handover, err error) {
		var amount decimal.Decimal
		if err := r.Scan(&h.Id, &h.On, &h.PublishedOn, &h.Currency, &amount, &h.Accounts, &h.Authority, &h.Reference); err != nil {
			return h, err
		}
		h.Amount = amount.String()
		return h, nil
	}); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, nil
}

// Handover sends the oldest unclaimed money to the authority and closes its
// accounts. The maker says how many accounts and how much was shown, so nobody
// sends something else than what a second person agreed to.
func Handover(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.HandoverInput) (int, error) {
	if err := cmp.Or(record.NewID(id, 0), record.Texts(map[string]*string{"reference": &in.Reference})); err != nil {
		return 0, err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := reach.Check(ctx, top); err != nil {
		return 0, err
	}
	rule, err := UnclaimedRule(ctx, tx)
	if err != nil {
		return 0, err
	}
	if c.BusinessDate.Before(in.PublishedOn.Add(rule.Days)) {
		return 0, httpapi.Wrong("published_on", "notice_too_short", "not enough days have passed since the notice was published")
	}
	types, err := organisation.PaymentTypes(ctx, tx)
	if err != nil {
		return 0, err
	}
	n := slices.IndexFunc(types, func(t coreapi.PaymentType) bool {
		return t.Id == in.PaymentTypeId && t.Status == coreapi.PaymentTypeStatusActive
	})
	if n < 0 {
		return 0, httpapi.Wrong("payment_type_id", "not_active", "this payment type does not exist or is switched off")
	}
	if types[n].IsCash {
		return 0, httpapi.Wrong("payment_type_id", "not_with_cash", "the authority is paid through a bank")
	}
	currency, err := organisation.Currency(ctx, tx, in.Currency)
	if err != nil {
		return 0, err
	}
	chosen, err := ids(ctx, tx, `SELECT a.id FROM accounts.account a WHERE`+ready+` ORDER BY a.used_on, a.id LIMIT $3`, in.Currency, in.PublishedOn.AddMonths(-12*rule.Years), atOnce)
	if err != nil {
		return 0, err
	}
	slices.SortFunc(chosen, func(a, b uuid.UUID) int { return cmp.Compare(a.String(), b.String()) })
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, chosen...)
	if err != nil {
		return 0, err
	}
	total := decimal.Zero
	for _, h := range all {
		total = total.Add(h.unclaimed)
	}
	shown, err := decimal.NewFromString(in.Amount)
	if err != nil {
		return 0, err
	}
	if len(chosen) != in.Accounts || !total.Equal(shown) || len(chosen) == 0 {
		return 0, httpapi.Problem{Status: 409, Code: "unclaimed_changed", Message: "the accounts have changed since; look at them again"}
	}
	if err := ledger.Moves(ctx, tx, c, in.Currency, total); err != nil {
		return 0, err
	}
	version, err := record.Save(ctx, tx, c, audit.Line{Record: HandoverRecord, ID: id, Office: top}, 0, map[string]error{"handover_pkey": record.Changed}, func() (*map[string]any, error) {
		var there bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM accounts.handover WHERE id = $1)`, id).Scan(&there); err != nil || !there {
			return nil, err
		}
		return &map[string]any{"name": "Unclaimed money, " + in.Reference, "amount": in.Currency + " " + total.StringFixed(int32(currency.Decimals())), "accounts": len(chosen), "to": rule.Authority, "published on": in.PublishedOn.String(), "paid with": types[n].Name}, nil
	}, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO accounts.handover (id, handed_on, published_on, currency, amount, accounts, authority, payment_type, reference, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			id, c.BusinessDate, in.PublishedOn, in.Currency, total, len(chosen), rule.Authority, in.PaymentTypeId, in.Reference, c.ID)
		return err
	})
	if err != nil {
		return version, err
	}
	b := booking{source: "accounts.handover", about: id, office: top, way: &in.PaymentTypeId, reference: in.Reference, note: "Unclaimed money for " + rule.Authority}
	type side struct{ office, account uuid.UUID }
	sums, order := map[side]decimal.Decimal{}, []side{}
	add := func(s side, amount decimal.Decimal) {
		if _, there := sums[s]; !there {
			order = append(order, s)
		}
		sums[s] = sums[s].Add(amount)
	}
	reason := "Sent to " + rule.Authority + ", " + in.Reference
	for _, one := range chosen {
		h := all[one]
		if h.terms.Books.Unclaimed == uuid.Nil {
			return version, problem("no_unclaimed", "the product has no account for unclaimed money any more")
		}
		add(side{h.office, h.terms.Books.Unclaimed}, h.unclaimed.Neg())
		add(side{top, h.terms.Books.Reference}, h.unclaimed)
		h.status, h.unclaimed, h.closedOn, h.reason = coreapi.AccountClosed, decimal.Zero, &c.BusinessDate, &reason
		if _, err := h.save(ctx, tx, c, func() error {
			if _, err := tx.Exec(ctx, `UPDATE accounts.account SET handover_id = $2 WHERE id = $1`, h.id, id); err != nil {
				return err
			}
			return h.ends(ctx, tx, c)
		}); err != nil {
			return version, err
		}
	}
	for _, s := range order {
		b.put(currency, s.office, s.account, sums[s])
	}
	_, err = b.book(ctx, tx, c)
	return version, err
}
