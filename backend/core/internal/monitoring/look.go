package monitoring

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
)

const (
	inOneGo = 2000 // movements
	// keepDays is a little more than the longest time that a rule looks back.
	keepDays = 100
	// fresh: an older day is only counted. It is too late to look at it.
	fresh = 7
	// history: with fewer days than these a client has no usual day yet, and
	// what is missing counts as nothing.
	history = 3
)

// adds is the end of an INSERT into the sums of the days.
const adds = `ON CONFLICT (client_id, currency, on_day) DO UPDATE SET money_in = d.money_in + excluded.money_in, money_out = d.money_out + excluded.money_out,
	cash_in = d.cash_in + excluded.cash_in, cash_out = d.cash_out + excluded.cash_out, lent = d.lent + excluded.lent, payments = d.payments + excluded.payments`

// Look reads the next movements, counts them into the sums of their days and
// asks the rules about the clients who made them. It runs beside the payments
// and never inside one. It says whether there is more to do now.
func (m *Module) Look(ctx context.Context, tx pgx.Tx) (more bool, err error) {
	// The time comes before the lock, because the lock gives this transaction
	// its number: whoever wrote something before this time has a lower one.
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return false, err
	}
	var after uuid.UUID
	var until *uuid.UUID
	var ready *bool
	var began bool
	err = tx.QueryRow(ctx, `SELECT after_id, until_id, mark < pg_snapshot_xmin(pg_current_snapshot()), began FROM monitoring.reader FOR UPDATE SKIP LOCKED`).Scan(&after, &until, &ready, &began)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // another server reads
	}
	if err != nil {
		return false, err
	}
	if until == nil {
		_, err := tx.Exec(ctx, `UPDATE monitoring.reader SET until_id = platform.first_key_of($1), mark = pg_current_xact_id(), began = false`, now)
		return true, err
	}
	if !*ready {
		return false, nil
	}
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return false, err
	}
	if !began {
		woken, err := accounts.Woken(ctx, tx, after, *until)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO monitoring.woken (account_id, on_day) SELECT unnest($1::uuid[]), $2 ON CONFLICT (account_id) DO UPDATE SET on_day = excluded.on_day`, woken, today); err != nil {
			return false, err
		}
	}
	list, err := accounts.SeenAfter(ctx, tx, after, *until, inOneGo)
	if err != nil {
		return false, err
	}
	all := added(list)
	if !began {
		if err := otherCash(ctx, tx, all, after, *until); err != nil {
			return false, err
		}
	}
	if err := count(ctx, tx, all); err != nil {
		return false, err
	}
	if err := m.ask(ctx, tx, today, list, all); err != nil {
		return false, err
	}
	if len(list) == inOneGo {
		_, err = tx.Exec(ctx, `UPDATE monitoring.reader SET after_id = $1, began = true`, list[inOneGo-1].ID)
		return true, err
	}
	_, err = tx.Exec(ctx, `UPDATE monitoring.reader SET after_id = until_id, until_id = NULL, mark = NULL, began = false`)
	return false, err
}

type clientDay struct {
	client   uuid.UUID
	currency string
	day      day.Date
}

type sums struct {
	in, out, cashIn, cashOut, lent decimal.Decimal
	payments                       int
}

func added(list []accounts.Seen) map[clientDay]*sums {
	all := map[clientDay]*sums{}
	for _, s := range list {
		k := clientDay{s.Client, s.Currency, s.Day}
		x := all[k]
		if x == nil {
			x = &sums{}
			all[k] = x
		}
		// Taking back a payment has the other sign, and makes the side smaller
		// on which the payment was.
		amount, came, n := s.Amount.Abs(), s.Amount.IsPositive() != s.Undoes, 1
		if s.Undoes {
			amount, n = amount.Neg(), -1
		}
		x.payments += n
		switch {
		case s.Kind == coreapi.MoveLoan:
			x.lent = x.lent.Add(amount)
			x.payments -= n
		case came:
			x.in = x.in.Add(amount)
			if s.Cash {
				x.cashIn = x.cashIn.Add(amount)
			}
		default:
			x.out = x.out.Add(amount)
			if s.Cash {
				x.cashOut = x.cashOut.Add(amount)
			}
		}
	}
	return all
}

func count(ctx context.Context, tx pgx.Tx, all map[clientDay]*sums) error {
	n := len(all)
	if n == 0 {
		return nil
	}
	who, money, days := make([]uuid.UUID, 0, n), make([]string, 0, n), make([]day.Date, 0, n)
	in, out, cashIn, cashOut, lent := make([]decimal.Decimal, 0, n), make([]decimal.Decimal, 0, n), make([]decimal.Decimal, 0, n), make([]decimal.Decimal, 0, n), make([]decimal.Decimal, 0, n)
	payments := make([]int, 0, n)
	for k, x := range all {
		who, money, days = append(who, k.client), append(money, k.currency), append(days, k.day)
		in, out, cashIn, cashOut, lent = append(in, x.in), append(out, x.out), append(cashIn, x.cashIn), append(cashOut, x.cashOut), append(lent, x.lent)
		payments = append(payments, x.payments)
	}
	_, err := tx.Exec(ctx, `INSERT INTO monitoring.day AS d SELECT * FROM unnest($1::uuid[], $2::text[], $3::date[], $4::numeric[], $5::numeric[], $6::numeric[], $7::numeric[], $8::numeric[], $9::integer[]) `+adds,
		who, money, days, in, out, cashIn, cashOut, lent, payments)
	return err
}

// found is what a rule says about a client on a day.
type found struct {
	rule     coreapi.MonitoringRuleKind
	client   uuid.UUID
	from, on day.Date
	amount   decimal.Decimal
	usual    *decimal.Decimal
	payments int
}

// ask puts the new movements before each active rule. The rules know amounts
// in the base currency only.
func (m *Module) ask(ctx context.Context, tx pgx.Tx, today day.Date, list []accounts.Seen, touched map[clientDay]*sums) error {
	all, err := rules(ctx, tx)
	if err != nil {
		return err
	}
	currency, err := base(ctx, tx)
	if err != nil {
		return err
	}
	if err := m.large(ctx, tx, today, all[coreapi.RuleLargeCash], currency.Code(), slices.Collect(maps.Keys(touched))); err != nil {
		return err
	}
	first := today.Add(-fresh)
	known := map[clientDay]bool{}
	var who []uuid.UUID
	var days []day.Date
	var out []accounts.Seen
	for _, s := range list {
		if s.Currency != currency.Code() || s.Undoes || s.Day.Before(first) {
			continue
		}
		if s.Kind != coreapi.MoveLoan && s.Amount.IsNegative() {
			out = append(out, s)
		}
		if k := (clientDay{s.Client, "", s.Day}); !known[k] {
			known[k] = true
			who, days = append(who, s.Client), append(days, s.Day)
		}
	}
	if len(who) == 0 {
		return nil
	}
	var hits []found
	add := func(more []found, err error) error {
		hits = append(hits, more...)
		return err
	}
	if r := all[coreapi.RuleUnusual]; r.active {
		// What a client takes out of a loan is explained by the loan.
		if err := add(asked(ctx, tx, r.kind, `
			SELECT t.client, t.day, t.day, x.amount, round(p.usual, $5), d.payments
			FROM unnest($1::uuid[], $2::date[]) t (client, day)
				JOIN monitoring.day d ON d.client_id = t.client AND d.currency = $3 AND d.on_day = t.day
				CROSS JOIN LATERAL (SELECT coalesce(sum(greatest(money_in, money_out)), 0) / greatest(count(*), $4) AS usual, coalesce(sum(lent), 0) AS lent
					FROM monitoring.day WHERE client_id = t.client AND currency = $3 AND on_day < t.day AND on_day >= t.day - $6::integer) p
				CROSS JOIN LATERAL (SELECT greatest(d.money_in, d.money_out - d.lent - p.lent) AS amount) x
			WHERE x.amount >= $7::numeric AND x.amount > p.usual * $8::integer`,
			who, days, currency.Code(), history, currency.Decimals(), r.days, r.amount, value(r.times))); err != nil {
			return err
		}
	}
	if r := all[coreapi.RuleInAndOut]; r.active {
		if err := add(asked(ctx, tx, r.kind, `
			SELECT t.client, w.first, t.day, w.money_in, NULL::numeric, w.payments
			FROM unnest($1::uuid[], $2::date[]) t (client, day)
				CROSS JOIN LATERAL (SELECT sum(money_in) AS money_in, sum(money_out) AS money_out, sum(payments)::integer AS payments, min(on_day) AS first
					FROM monitoring.day WHERE client_id = t.client AND currency = $3 AND on_day <= t.day AND on_day > t.day - $4::integer) w
			WHERE w.money_in >= $5::numeric AND w.money_out * 100 >= w.money_in * $6::integer`,
			who, days, currency.Code(), r.days, r.amount, value(r.percent))); err != nil {
			return err
		}
	}
	if r := all[coreapi.RuleManySmall]; r.active {
		var savers []uuid.UUID
		least := r.amount.Mul(decimal.NewFromInt(int64(value(r.percent)))).Shift(-2)
		for _, s := range list {
			if s.Cash && s.Kind == coreapi.MoveDeposit && !s.Undoes && s.Currency == currency.Code() && !s.Amount.LessThan(least) && s.Amount.LessThan(r.amount) {
				savers = append(savers, s.Client)
			}
		}
		if len(savers) > 0 {
			totals, err := accounts.CashDeposits(ctx, tx, savers, currency.Code(), today.Add(1-r.days), least, r.amount)
			if err != nil {
				return err
			}
			for _, t := range totals {
				if t.Number >= value(r.times) && !t.Amount.LessThan(r.amount) {
					hits = append(hits, found{rule: r.kind, client: t.Client, from: t.First, on: today, amount: t.Amount, payments: t.Number})
				}
			}
		}
	}
	if r := all[coreapi.RuleSlept]; r.active && len(out) > 0 {
		ids := make([]uuid.UUID, len(out))
		for n, s := range out {
			ids[n] = s.Account
		}
		rows, err := tx.Query(ctx, `SELECT account_id FROM monitoring.woken WHERE account_id = ANY($1) AND on_day > $2`, ids, today.Add(-r.days))
		if err != nil {
			return err
		}
		woken, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		slept := map[uuid.UUID]bool{}
		for _, id := range woken {
			slept[id] = true
		}
		for _, s := range out {
			if slept[s.Account] && !s.Amount.Abs().LessThan(r.amount) {
				hits = append(hits, found{rule: r.kind, client: s.Client, from: s.Day, on: s.Day, amount: s.Amount.Abs(), payments: 1})
			}
		}
	}
	return m.alert(ctx, tx, today, currency.Code(), all, hits)
}

func asked(ctx context.Context, tx pgx.Tx, kind coreapi.MonitoringRuleKind, sql string, args ...any) ([]found, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (f found, err error) {
		f.rule = kind
		return f, r.Scan(&f.client, &f.from, &f.on, &f.amount, &f.usual, &f.payments)
	})
}

// alert writes down what the rules found. One rule tells of a client once for
// the days that it looks at together, and not again for each payment.
func (m *Module) alert(ctx context.Context, tx pgx.Tx, today day.Date, currency string, all map[coreapi.MonitoringRuleKind]rule, hits []found) error {
	if len(hits) == 0 {
		return nil
	}
	days, err := Days(ctx, tx)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(hits))
	for n, f := range hits {
		ids[n] = f.client
	}
	who, err := clients.Shorts(ctx, tx, ids)
	if err != nil {
		return err
	}
	due := map[uuid.UUID]day.Date{}
	var c *change.Record
	for _, f := range hits {
		quiet := f.on.Add(-all[f.rule].days)
		if f.rule == coreapi.RuleUnusual { // its days say what is usual
			quiet = f.on.Add(-1)
		}
		var told bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM monitoring.alert WHERE client_id = $1 AND rule = $2 AND until_day > $3)`, f.client, f.rule, quiet).Scan(&told); err != nil {
			return err
		}
		if told {
			continue
		}
		if c == nil {
			made, err := change.OnServer(ctx, tx, "monitoring.alert.find", today, change.ServerWork)
			if err != nil {
				return err
			}
			c = &made
		}
		office := who[f.client].Office
		if _, there := due[office]; !there {
			if due[office], err = organisation.After(ctx, tx, office, today, days.Alerts); err != nil {
				return err
			}
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO monitoring.alert (rule, client_id, office_id, currency, amount, usual, payments, from_day, until_day, due_on, change_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`, f.rule, f.client, office, currency, f.amount, f.usual, f.payments, f.from, f.on, due[office], c.ID).Scan(&id); err != nil {
			return err
		}
		line, err := alertLine(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := audit.Changed(ctx, tx, *c, audit.Line{Record: AlertRecord, ID: id, Office: office, New: line}); err != nil {
			return err
		}
	}
	return nil
}

// Give finds an owner for alerts that have none: of those who may decide, the
// one with the fewest open alerts. It tells each of them once.
func (m *Module) Give(ctx context.Context, tx pgx.Tx, k *personal.Keys) error {
	if err := m.tellHeld(ctx, tx, k); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id, office_id FROM monitoring.alert WHERE state = 'open' AND owner_id IS NULL ORDER BY id LIMIT 200 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	type open struct{ id, office uuid.UUID }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (o open, err error) { return o, r.Scan(&o.id, &o.office) })
	if err != nil || len(list) == 0 {
		return err
	}
	busy := map[uuid.UUID]int{}
	rows, err = tx.Query(ctx, `SELECT owner_id, count(*) FROM monitoring.alert WHERE state = 'open' AND owner_id IS NOT NULL GROUP BY 1`)
	if err != nil {
		return err
	}
	var id uuid.UUID
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { busy[id] = n; return nil }); err != nil {
		return err
	}
	can, tell := map[uuid.UUID][]uuid.UUID{}, []uuid.UUID{}
	for _, a := range list {
		if _, there := can[a.office]; !there {
			if can[a.office], err = access.WhoMakes(ctx, tx, decidesAlerts, a.office); err != nil {
				return err
			}
		}
		var best uuid.UUID
		for _, u := range can[a.office] {
			if best == uuid.Nil || busy[u] < busy[best] {
				best = u
			}
		}
		if best == uuid.Nil {
			continue
		}
		busy[best]++
		tell = append(tell, best)
		if _, err := tx.Exec(ctx, `UPDATE monitoring.alert SET owner_id = $2 WHERE id = $1`, a.id, best); err != nil {
			return err
		}
	}
	return m.Staff(ctx, tx, k, tell, yours, nil)
}

// Remind tells owners once a day that something of theirs is late.
func (m *Module) Remind(ctx context.Context, tx pgx.Tx, k *personal.Keys) error {
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		WITH a AS (UPDATE monitoring.alert SET late_told = $1 WHERE state = 'open' AND due_on < $1 AND late_told IS DISTINCT FROM $1 RETURNING owner_id),
			c AS (UPDATE monitoring.inquiry SET late_told = $1 WHERE state <> 'closed' AND due_on < $1 AND late_told IS DISTINCT FROM $1 RETURNING owner_id)
		SELECT owner_id FROM a WHERE owner_id IS NOT NULL UNION SELECT owner_id FROM c WHERE owner_id IS NOT NULL`, today)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if len(users) > 0 {
		if err := m.Staff(ctx, tx, k, users, late, nil); err != nil {
			return err
		}
	}
	// Large cash has no owner, so all who can work on it hear of it.
	rows, err = tx.Query(ctx, `WITH late AS (UPDATE monitoring.large SET late_told = $1 WHERE state IN ('open', 'ready') AND due_on < $1 AND late_told IS DISTINCT FROM $1 RETURNING office_id) SELECT DISTINCT office_id FROM late`, today)
	if err != nil {
		return err
	}
	offices, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	return m.tellThose(ctx, tx, k, savesLarge, offices, lateCash)
}

// tellThose tells everybody who may do something in one of the offices, once.
func (m *Module) tellThose(ctx context.Context, tx pgx.Tx, k *personal.Keys, may action.Name, offices []uuid.UUID, kind string) error {
	var users []uuid.UUID
	for _, o := range offices {
		more, err := access.WhoMakes(ctx, tx, may, o)
		if err != nil {
			return err
		}
		users = append(users, more...)
	}
	slices.SortFunc(users, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if users = slices.Compact(users); len(users) == 0 {
		return nil
	}
	return m.Staff(ctx, tx, k, users, kind, nil)
}

// Forget removes sums that no rule looks at any more. It says whether there
// are more of them.
func Forget(ctx context.Context, tx pgx.Tx) (more bool, err error) {
	const most = 20_000
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM monitoring.woken WHERE on_day < $1`, today.Add(-keepDays)); err != nil {
		return false, err
	}
	gone, err := tx.Exec(ctx, `DELETE FROM monitoring.day WHERE ctid = ANY(ARRAY(SELECT ctid FROM monitoring.day WHERE on_day < $1 LIMIT $2))`, today.Add(-keepDays), most)
	return gone.RowsAffected() == most, err
}
