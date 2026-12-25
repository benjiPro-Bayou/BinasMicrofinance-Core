package cash

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// turn is a drawer from its opening to its closing, for one person.
type turn struct {
	ID, Drawer, Office, User uuid.UUID
	Date                     day.Date
	Open                     bool
	OpenedAt                 time.Time
	ClosedAt                 *time.Time
	Name                     string
	Most                     limits
}

func (t turn) place() place { return place{id: t.ID, office: t.Office, turn: t.ID} }

func (t turn) limit(currency money.Currency) (*money.Amount, error) { return t.Most.of(currency) }

func turns(ctx context.Context, q database.Querier, where string, args ...any) ([]turn, error) {
	rows, err := q.Query(ctx, `
		SELECT t.id, t.drawer_id, t.office_id, t.user_id, t.business_date, t.state = 'open', uuid_extract_timestamp(t.id), t.closed_at, d.name, d.most
		FROM cash.turn t JOIN cash.drawer d ON d.id = t.drawer_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[turn])
}

// mine gives the open drawer of whoever makes a change, and keeps it open
// until the transaction ends.
func mine(ctx context.Context, tx pgx.Tx, c change.Record) (turn, error) {
	return mineNow(ctx, tx, c, " FOR SHARE OF t")
}

func mineNow(ctx context.Context, tx pgx.Tx, c change.Record, lock string) (turn, error) {
	if c.Actor.Kind != change.User {
		return turn{}, ErrNoDrawer
	}
	list, err := turns(ctx, tx, `t.user_id = $1 AND t.state = 'open'`+lock, c.Actor.ID)
	if err != nil {
		return turn{}, err
	}
	if len(list) == 0 {
		return turn{}, ErrNoDrawer
	}
	return list[0], nil
}

// openTurn gives an open drawer of an office.
func openTurn(ctx context.Context, tx pgx.Tx, id, office uuid.UUID, how string) (turn, error) {
	list, err := turns(ctx, tx, `t.id = $1 AND t.office_id = $2 AND t.state = 'open' FOR `+how+` OF t`, id, office)
	if err != nil {
		return turn{}, err
	}
	if len(list) == 0 {
		return turn{}, errNotOpen
	}
	return list[0], nil
}

// Open opens a drawer for whoever asks, on the day of today.
func Open(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CashOpen) error {
	d, err := oneDrawer(ctx, tx, in.DrawerId)
	if err != nil {
		return err
	}
	if d == nil || c.Actor.Kind != change.User {
		return errNotYours
	}
	given, err := cashiers(ctx, tx, `WHERE drawer_id = $1 AND user_id = $2 AND $3::date BETWEEN starts_on AND ends_on FOR SHARE`, d.ID, c.Actor.ID, c.BusinessDate)
	if err != nil {
		return err
	}
	if len(given) == 0 {
		return errNotYours
	}
	if d.Status != coreapi.CashDrawerActive {
		return problem("drawer_disabled", "this drawer is switched off")
	}
	if err := start(ctx, tx, c, d.Office); err != nil {
		return err
	}
	t := turn{Drawer: d.ID, Office: d.Office, User: c.Actor.ID, Date: c.BusinessDate, Open: true, Name: d.Name, Most: d.Most}
	if err := tx.QueryRow(ctx, `INSERT INTO cash.turn (drawer_id, office_id, user_id, business_date, change_id) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		t.Drawer, t.Office, t.User, t.Date, c.ID).Scan(&t.ID); err != nil {
		return inWords(err)
	}
	var amounts []money.Amount
	asked := []string{}
	for n, x := range in.Cash {
		a, err := some(ctx, tx, fmt.Sprintf("cash.%d.", n), x.Currency, x.Amount)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(amounts, func(o money.Amount) bool { return o.Currency() == a.Currency() }) {
			return httpapi.Wrong(fmt.Sprintf("cash.%d.currency", n), "used_twice", "each currency counts once")
		}
		amounts, asked = append(amounts, a), append(asked, told(a))
	}
	if err := saved(ctx, tx, c, audit.Line{Record: turnRecord, ID: t.ID, Office: t.Office, New: map[string]any{"name": t.Name, "cashier": t.User, "state": "open", "cash_from_the_vault": asked}}); err != nil {
		return err
	}
	for n, a := range amounts {
		if err := toDrawer(ctx, tx, c, t, a, in.Cash[n].Note); err != nil {
			return err
		}
	}
	return moves(ctx, tx, c, amounts...)
}

// saved writes the line in the audit trail and the event of a record that has
// no version.
func saved(ctx context.Context, tx pgx.Tx, c change.Record, l audit.Line) error {
	if err := audit.Changed(ctx, tx, c, l); err != nil {
		return err
	}
	return events.Append(ctx, tx, c, l.Record+".saved", 1, record.Event{ID: &l.ID, Version: 1})
}

// CloseMine counts and closes the drawer of whoever asks.
func CloseMine(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CashClose) error {
	t, err := mineNow(ctx, tx, c, "")
	if err != nil {
		return err
	}
	if t.ID != in.TurnId {
		return errNotOpen
	}
	return closeTurn(ctx, tx, c, t, in, false)
}

// CloseOther closes the drawer of somebody who cannot do it. What is on its
// way from or to this drawer stays where it was.
func CloseOther(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CashClose) error {
	d, err := oneDrawer(ctx, tx, id)
	if err != nil {
		return err
	}
	if d == nil {
		return record.NotFound
	}
	t, err := turns(ctx, tx, `t.id = $1 AND t.drawer_id = $2 AND t.state = 'open'`, in.TurnId, id)
	if err != nil {
		return err
	}
	if len(t) == 0 {
		return errNotOpen
	}
	return closeTurn(ctx, tx, c, t[0], in, true)
}

func closeTurn(ctx context.Context, tx pgx.Tx, c change.Record, t turn, in coreapi.CashClose, other bool) error {
	if err := start(ctx, tx, c, t.Office); err != nil {
		return err
	}
	// Alone from here on: payments that began wait, and then find it closed.
	t, err := openTurn(ctx, tx, t.ID, t.Office, "UPDATE")
	if err != nil {
		return err
	}
	way, err := tx.Query(ctx, `SELECT id FROM cash.move WHERE state = 'on_the_way' AND (from_turn = $1 OR to_turn = $1) ORDER BY id`, t.ID)
	if err != nil {
		return err
	}
	open, err := pgx.CollectRows(way, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if len(open) > 0 && !other {
		return errOnTheWay
	}
	for _, id := range open {
		if err := stop(ctx, tx, c, id, "The drawer was closed by somebody else"); err != nil {
			return err
		}
	}
	k, _, err := currencies(ctx, tx)
	if err != nil {
		return err
	}
	counted, err := settle(ctx, tx, c, k, t.place(), in.Counts)
	if err != nil {
		return err
	}
	for _, x := range counted.list {
		if x.counted.IsZero() {
			continue
		}
		if err := toVault(ctx, tx, c, t, x.counted, x.notes, nil, "cash.close"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE cash.turn SET state = 'closed', closed_at = clock_timestamp(), closed_by = $2 WHERE id = $1`, t.ID, c.Actor.ID); err != nil {
		return inWords(err)
	}
	if err := saved(ctx, tx, c, audit.Line{Record: turnRecord, ID: t.ID, Office: t.Office, Old: map[string]any{"name": t.Name, "cashier": t.User, "state": "open"},
		New: counted.values(map[string]any{"name": t.Name, "cashier": t.User, "state": "closed"})}); err != nil {
		return err
	}
	return moves(ctx, tx, c, counted.amounts()...)
}

// count is what somebody counted in one currency.
type count struct {
	counted, expected, difference money.Amount
	notes                         coreapi.CashNotes
	reason                        *string
}

type counted struct{ list []count }

// amounts is how much a checker answers for. Cash that should be there and is
// not counts too.
func (x counted) amounts() (out []money.Amount) {
	for _, n := range x.list {
		if n.difference.IsNegative() {
			out = append(out, n.expected)
		} else {
			out = append(out, n.counted)
		}
	}
	return out
}

func (x counted) values(v map[string]any) map[string]any {
	all, wrong, reasons := []string{}, []string{}, []string{}
	for _, n := range x.list {
		all = append(all, told(n.counted))
		if !n.difference.IsZero() {
			wrong = append(wrong, told(n.difference))
			reasons = append(reasons, *n.reason)
		}
	}
	v["counted"] = all
	if len(wrong) > 0 {
		v["difference"], v["reason"] = wrong, reasons
	}
	return v
}

// settle takes the counts of all currencies at a place and books what is
// missing or too much. Every currency with cash must be counted.
func settle(ctx context.Context, tx pgx.Tx, c change.Record, k kinds, p place, in []coreapi.CashCountInput) (counted, error) {
	var out counted
	seen := map[string]bool{}
	for n, x := range in {
		at := fmt.Sprintf("counts.%d.", n)
		if seen[x.Currency] {
			return out, httpapi.Wrong(at+"currency", "used_twice", "each currency counts once")
		}
		seen[x.Currency] = true
		one, err := countOne(ctx, tx, c, k, p, at, x)
		if err != nil {
			return out, err
		}
		out.list = append(out.list, one)
	}
	rows, err := tx.Query(ctx, `SELECT currency FROM cash.balance WHERE place_id = $1 AND amount <> 0 ORDER BY currency`, p.id)
	if err != nil {
		return out, err
	}
	there, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return out, err
	}
	for _, code := range there {
		if !seen[code] {
			return out, httpapi.Wrong("counts", "count_missing", "count the cash in "+code+" too")
		}
	}
	return out, nil
}

func countOne(ctx context.Context, tx pgx.Tx, c change.Record, k kinds, p place, at string, in coreapi.CashCountInput) (count, error) {
	out := count{notes: in.Notes, reason: empty(in.Reason)}
	if err := record.Texts(map[string]*string{at + "reason": out.reason}); err != nil {
		return out, err
	}
	currency, err := k.of(in.Currency)
	if err != nil {
		return out, err
	}
	if out.counted, err = k.sum(at+"notes", in.Currency, in.Notes); err != nil {
		return out, err
	}
	if out.expected, err = money.Parse(in.Expected, currency); err != nil {
		return out, httpapi.Wrong(at+"expected", "amount_wrong", "this amount has too many decimals")
	}
	// Nothing goes in or out until this change is saved.
	if _, err := tx.Exec(ctx, `SELECT FROM cash.balance WHERE place_id = $1 AND currency = $2 FOR UPDATE`, p.id, in.Currency); err != nil {
		return out, err
	}
	now, held, err := p.has(ctx, tx, currency)
	if err != nil {
		return out, err
	}
	if same, err := now.Compare(out.expected); err != nil || same != 0 {
		if err == nil {
			err = httpapi.Problem{Status: 409, Code: "cash_changed", Message: "cash went in or out after the count; count again", Field: at + "expected"}
		}
		return out, err
	}
	if out.difference, err = out.counted.Sub(out.expected); err != nil {
		return out, err
	}
	if !out.difference.IsZero() && out.reason == nil {
		return out, httpapi.Wrong(at+"reason", "field_missing", "say why the cash is not the same")
	}
	if out.difference.IsZero() {
		out.reason = nil
	}
	if out.counted.Decimal().LessThan(held.Decimal()) {
		return out, problem("cash_on_the_way", "cash of this count is on its way to a drawer; accept or refuse it first")
	}
	var id uuid.UUID
	if id, err = keepCount(ctx, tx, c, p, out, "booked"); err != nil || out.difference.IsZero() {
		return out, err
	}
	if _, _, err := p.book(ctx, tx, c, line{kind: coreapi.CashLineDifference, source: "cash.difference", sourceID: id, amount: out.difference}); err != nil {
		return out, err
	}
	here, err := accountOf(ctx, tx, p)
	if err != nil {
		return out, err
	}
	if out.difference.IsPositive() {
		other, err := ledger.AccountFor(ctx, tx, ledger.CashSurplus)
		if err != nil {
			return out, err
		}
		return out, books(ctx, tx, c, p.office, "cash.difference", id, out.difference, here, other)
	}
	other, err := ledger.AccountFor(ctx, tx, ledger.CashShortage)
	if err != nil {
		return out, err
	}
	return out, books(ctx, tx, c, p.office, "cash.difference", id, out.difference.Neg(), other, here)
}

func accountOf(ctx context.Context, q database.Querier, p place) (uuid.UUID, error) {
	if p.turn == uuid.Nil {
		return ledger.AccountFor(ctx, q, ledger.CashAtVault)
	}
	return ledger.AccountFor(ctx, q, ledger.CashWithTellers)
}

func keepCount(ctx context.Context, tx pgx.Tx, c change.Record, p place, x count, kind string) (id uuid.UUID, err error) {
	notes := x.notes
	if notes == nil {
		notes = coreapi.CashNotes{}
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO cash.count (place_id, turn_id, office_id, business_date, currency, notes, counted, expected, kind, reason, user_id, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9, $10, $11, $12) RETURNING id`,
		p.id, orNull(p.turn), p.office, c.BusinessDate, x.counted.Currency().Code(), notes, x.counted.Decimal().String(), x.expected.Decimal().String(), kind, x.reason, c.Actor.ID, c.ID).Scan(&id)
	return id, err
}

// Look keeps what somebody counted in the own drawer. Nothing is booked.
func Look(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CashLook) (out coreapi.CashCounted, err error) {
	t, err := mine(ctx, tx, c)
	if err != nil {
		return out, err
	}
	k, _, err := currencies(ctx, tx)
	if err != nil {
		return out, err
	}
	x := count{notes: in.Notes, reason: empty(in.Note)}
	if err := record.Texts(map[string]*string{"note": x.reason}); err != nil {
		return out, err
	}
	if x.counted, err = k.sum("notes", in.Currency, in.Notes); err != nil {
		return out, err
	}
	if x.expected, _, err = t.place().has(ctx, tx, x.counted.Currency()); err != nil {
		return out, err
	}
	if x.difference, err = x.counted.Sub(x.expected); err != nil {
		return out, err
	}
	id, err := keepCount(ctx, tx, c, t.place(), x, "look")
	if err != nil {
		return out, err
	}
	out = coreapi.CashCounted{Counted: x.counted.String(), Expected: x.expected.String(), Difference: x.difference.String()}
	return out, saved(ctx, tx, c, audit.Line{Record: countRecord, ID: id, Office: t.Office,
		New: map[string]any{"name": t.Name, "counted": told(x.counted), "expected": told(x.expected), "difference": told(x.difference)}})
}

// EndDay is the step of the day end: every drawer must be closed and counted.
// From here on nobody opens one on this day.
func EndDay(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if _, err := tx.Exec(ctx, `UPDATE cash.day_over SET date = greatest(date, $1)`, c.BusinessDate); err != nil {
		return err
	}
	open, err := turns(ctx, tx, `t.state = 'open' ORDER BY t.id LIMIT 6`)
	if err != nil || len(open) == 0 {
		return err
	}
	ids := make([]uuid.UUID, len(open))
	for n, t := range open {
		ids[n] = t.Office
	}
	offices, err := organisation.OfficeNames(ctx, tx, ids)
	if err != nil {
		return err
	}
	text := ""
	for n, t := range open {
		if n == 5 {
			text += " and others"
			break
		}
		if n > 0 {
			text += ", "
		}
		text += offices[t.Office] + " " + t.Name
	}
	return fmt.Errorf("drawers are still open: %s", text)
}
