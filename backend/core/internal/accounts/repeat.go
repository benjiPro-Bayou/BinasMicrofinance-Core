package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/record"
)

// States is the action with which a client turns the statement of each month
// on or off.
const States action.Name = "accounts.own.statement"

// What clients set up themselves, without staff: payments that repeat, and a
// statement each month.

// Repeats are the standing instructions of the accounts that the client owns
// alone, the newest first. Staff may have made some of them.
func Repeats(ctx context.Context, q database.Querier, client uuid.UUID) ([]coreapi.Standing, error) {
	list, err := standings(ctx, q, `JOIN accounts.account a ON a.id = s.account_id WHERE a.client_id = $1`+alone+` ORDER BY s.status = 'active' DESC, s.id DESC LIMIT 200`, client)
	if err != nil {
		return nil, err
	}
	return showStandings(ctx, q, list, 1)
}

// EndRepeat ends one of them. A second time changes nothing.
func (m *Module) EndRepeat(ctx context.Context, tx pgx.Tx, c change.Record, client, id uuid.UUID) error {
	list, err := standings(ctx, tx, `JOIN accounts.account a ON a.id = s.account_id WHERE s.id = $2 AND a.client_id = $1`+alone, client, id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return record.NotFound
	}
	if list[0].status != coreapi.StandingActive {
		return record.Same
	}
	_, err = m.EndStanding(ctx, tx, c, list[0].from, id, coreapi.AccountStopEnd{Reason: "Stopped by the client"})
	return err
}

// MonthlyStatements says for which accounts of a client a statement comes each
// month.
func MonthlyStatements(ctx context.Context, q database.Querier, client uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT r.account_id FROM accounts.statement_rule r JOIN accounts.account a ON a.id = r.account_id WHERE a.client_id = $1`+alone+` ORDER BY r.account_id`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// SetMonthly turns it on or off. The first one is that of this month.
func SetMonthly(ctx context.Context, tx pgx.Tx, c change.Record, client, id uuid.UUID, on bool) error {
	list, err := read(ctx, tx, `WHERE a.client_id = $1 AND a.id = $2`+alone, client, id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return record.NotFound
	}
	var done pgconn.CommandTag
	if on {
		done, err = tx.Exec(ctx, `INSERT INTO accounts.statement_rule (account_id, ready_until, change_id) VALUES ($1, $2, $3) ON CONFLICT (account_id) DO NOTHING`, id, lastMonth(c.BusinessDate), c.ID)
	} else {
		done, err = tx.Exec(ctx, `DELETE FROM accounts.statement_rule WHERE account_id = $1`, id)
	}
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return record.Same
	}
	said := func(on bool) map[string]any { return map[string]any{"number": list[0].number, "monthly_statement": on} }
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: list[0].office, Old: said(!on), New: said(on)})
}

// lastMonth is the last day of the month before.
func lastMonth(date day.Date) day.Date { return firstOf(date).Add(-1) }

func firstOf(date day.Date) day.Date {
	_, _, on := date.Parts()
	return date.Add(1 - on)
}

// Ready is a statement that came by itself.
type Ready struct {
	Account             uuid.UUID
	From, Until, MadeOn day.Date
}

// ReadyStatements are those of the last two years.
func ReadyStatements(ctx context.Context, q database.Querier, client uuid.UUID) ([]Ready, error) {
	rows, err := q.Query(ctx, `SELECT s.account_id, s.from_on, s.until_on, s.made_on FROM accounts.statement_ready s JOIN accounts.account a ON a.id = s.account_id WHERE a.client_id = $1`+alone+` ORDER BY s.from_on DESC, s.account_id LIMIT 240`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Ready])
}

// Stating gives the next accounts whose statement of the last month is due.
func Stating(ctx context.Context, tx pgx.Tx, date day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, tx, `SELECT account_id FROM accounts.statement_rule WHERE ready_until < $1 AND account_id > $2 ORDER BY account_id LIMIT $3`, lastMonth(date), after, limit)
}

// State makes them ready and tells the clients.
func State(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, ids...)
	if err != nil {
		return err
	}
	until := lastMonth(c.BusinessDate)
	for _, id := range ids {
		h := all[id]
		from := firstOf(until)
		if from.Before(h.openedOn) {
			from = h.openedOn
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts.statement_rule SET ready_until = $2 WHERE account_id = $1`, id, until); err != nil {
			return err
		}
		if h.over() || until.Before(from) {
			continue
		}
		done, err := tx.Exec(ctx, `INSERT INTO accounts.statement_ready (account_id, from_on, until_on, made_on) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, id, from, until, c.BusinessDate)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 1 {
			if err := h.tells(ctx, tx, "accounts.statement_ready", map[string]string{"from": from.String(), "until": until.String()}); err != nil {
				return err
			}
		}
	}
	return nil
}

// OfYear gives the accounts that a client owned alone in a time, also those
// that are closed by now.
func OfYear(ctx context.Context, q database.Querier, client uuid.UUID, from, until day.Date) ([]coreapi.Account, error) {
	list, err := read(ctx, q, `WHERE a.client_id = $1 AND a.status <> 'withdrawn' AND a.opened_on <= $3 AND (a.closed_on IS NULL OR a.closed_on >= $2)
		AND NOT EXISTS (SELECT FROM accounts.person p WHERE p.account_id = a.id AND p.role = 'owner' AND p.until_on IS NULL) ORDER BY a.id LIMIT 200`, client, from, until)
	if err != nil {
		return nil, err
	}
	all, err := look(ctx, q, list, until)
	if err != nil {
		return nil, err
	}
	return show(ctx, q, all)
}

// Earned is the interest of a year and the tax on it. What was taken back is
// not in it.
type Earned struct{ Interest, Tax decimal.Decimal }

func EarnedIn(ctx context.Context, q database.Querier, ids []uuid.UUID, from, until day.Date) (map[uuid.UUID]Earned, error) {
	rows, err := q.Query(ctx, `SELECT account_id, coalesce(sum(amount) FILTER (WHERE kind = 'interest'), 0), coalesce(-sum(amount) FILTER (WHERE kind = 'tax'), 0)
		FROM accounts.movement WHERE account_id = ANY($1) AND id >= $2 AND business_date BETWEEN $3 AND $4 AND kind IN ('interest', 'tax') GROUP BY account_id`, ids, since(from), from, until)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]Earned{}
	var id uuid.UUID
	var e Earned
	_, err = pgx.ForEachRow(rows, []any{&id, &e.Interest, &e.Tax}, func() error { out[id] = e; return nil })
	return out, err
}
