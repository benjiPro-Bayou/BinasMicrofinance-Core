package ledger

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/program"
)

// Count brings the totals of the days and the busy accounts up to date. It
// runs in the background; nothing waits for it.
func Count(ctx context.Context, i *program.Institution) error {
	if _, err := i.Pool.Exec(ctx, `SELECT ledger.count_totals()`); err != nil {
		return fmt.Errorf("ledger totals: %w", err)
	}
	rows, err := i.Pool.Query(ctx, `SELECT DISTINCT customer_id FROM ledger.busy_amount`)
	if err != nil {
		return err
	}
	busy, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range busy {
		if _, err := i.Pool.Exec(ctx, `SELECT ledger.add_busy($1)`, id); err != nil {
			return fmt.Errorf("busy account: %w", err)
		}
	}
	return nil
}

// Difference is something in the books that does not fit. There is never one;
// if there is, no payment may go on before somebody looked.
type Difference struct{ What, About, Left, Right string }

// Check adds everything up again: debit against credit of each office and
// currency, the kept totals against the lines, the balances of the client
// accounts against their account in the ledger, what offices owe each other,
// and the money that is not matched yet. The lines of closed days were added
// up when they were closed; those sums stand for them here.
func Check(ctx context.Context, q database.Querier) ([]Difference, error) {
	rows, err := q.Query(ctx, `
		WITH closed AS (
			SELECT f.account_id, f.office_id, f.currency, f.debit, f.credit FROM ledger.frozen f JOIN ledger.closed c ON c.office_id = f.office_id AND c.until = f.until
		), open_from AS MATERIALIZED (
			-- An entry is dated at most 7 days after it was booked, so its key tells the oldest part to look in.
			SELECT platform.first_key_of(CASE WHEN EXISTS (SELECT FROM ledger.account_total t LEFT JOIN ledger.closed c ON c.office_id = t.office_id WHERE c.until IS NULL)
				THEN 'epoch'::timestamptz ELSE coalesce((SELECT min(until) - 8 FROM ledger.closed), 'epoch')::timestamptz END) AS key
		), lines AS (
			SELECT account_id, office_id, currency, sum(debit) AS debit, sum(credit) AS credit FROM (
				SELECT account_id, office_id, currency, debit, credit FROM closed
				UNION ALL SELECT l.account_id, l.office_id, l.currency, l.debit, l.credit FROM ledger.line l LEFT JOIN ledger.closed c ON c.office_id = l.office_id
					WHERE l.entry_id >= (SELECT key FROM open_from) AND (c.until IS NULL OR l.business_date > c.until)) x GROUP BY 1, 2, 3
		), until_closed AS (
			SELECT x.account_id, x.office_id, x.currency, sum(x.debit) AS debit, sum(x.credit) AS credit FROM (
				SELECT account_id, office_id, currency, business_date, debit, credit FROM ledger.day_total
				UNION ALL SELECT account_id, office_id, currency, business_date, debit, credit FROM ledger.uncounted) x
				JOIN ledger.closed c ON c.office_id = x.office_id AND x.business_date <= c.until GROUP BY 1, 2, 3
		), kept AS (
			SELECT account_id, office_id, currency, sum(debit) AS debit, sum(credit) AS credit FROM (
				SELECT account_id, office_id, currency, debit, credit FROM ledger.account_total
				UNION ALL SELECT account_id, office_id, currency, debit, credit FROM ledger.uncounted) x GROUP BY 1, 2, 3
		), days AS (
			SELECT account_id, office_id, currency, sum(debit) AS debit, sum(credit) AS credit FROM (
				SELECT account_id, office_id, currency, debit, credit FROM ledger.day_total
				UNION ALL SELECT account_id, office_id, currency, debit, credit FROM ledger.uncounted) x GROUP BY 1, 2, 3
		), clients AS (
			SELECT customer_id, sum(debit) - sum(credit) AS moved FROM ledger.line WHERE customer_id IS NOT NULL GROUP BY 1
		)
		SELECT 'debit and credit', office_id || ' ' || currency, sum(debit)::text, sum(credit)::text FROM lines GROUP BY office_id, currency HAVING sum(debit) <> sum(credit)
		UNION ALL
		SELECT 'total', concat_ws(' ', account_id, office_id, currency), coalesce(l.debit || ' ' || l.credit, 'nothing'), coalesce(k.debit || ' ' || k.credit, 'nothing')
			FROM lines l FULL JOIN kept k USING (account_id, office_id, currency) WHERE (l.debit, l.credit) IS DISTINCT FROM (k.debit, k.credit)
		UNION ALL
		SELECT 'days', concat_ws(' ', account_id, office_id, currency), coalesce(l.debit || ' ' || l.credit, 'nothing'), coalesce(d.debit || ' ' || d.credit, 'nothing')
			FROM lines l FULL JOIN days d USING (account_id, office_id, currency) WHERE (l.debit, l.credit) IS DISTINCT FROM (d.debit, d.credit)
		UNION ALL
		SELECT 'closed days', concat_ws(' ', account_id, office_id, currency), coalesce(c.debit || ' ' || c.credit, 'nothing'), coalesce(d.debit || ' ' || d.credit, 'nothing')
			FROM closed c FULL JOIN until_closed d USING (account_id, office_id, currency) WHERE (c.debit, c.credit) IS DISTINCT FROM (d.debit, d.credit)
		UNION ALL
		SELECT 'between offices', k.currency, sum(k.debit)::text, sum(k.credit)::text
			FROM kept k JOIN ledger.mapping m ON m.activity = 'between_offices' AND m.account_id = k.account_id
			GROUP BY k.account_id, k.currency HAVING sum(k.debit - k.credit) <> ledger.opened_between(k.account_id, k.currency)
		UNION ALL
		SELECT 'not matched yet', concat_ws(' ', account_id, office_id, currency), coalesce(k.credit - k.debit, 0)::text, coalesce(s.amount, 0)::text
			FROM (SELECT account_id, office_id, currency, sum(CASE direction WHEN 'in' THEN amount ELSE -amount END) AS amount FROM ledger.suspense WHERE solved_on IS NULL GROUP BY 1, 2, 3) s
			FULL JOIN (SELECT * FROM kept WHERE account_id IN (SELECT account_id FROM ledger.mapping WHERE activity = 'suspense' UNION SELECT account_id FROM ledger.suspense)) k
				USING (account_id, office_id, currency) WHERE coalesce(k.credit - k.debit, 0) <> coalesce(s.amount, 0)
		UNION ALL
		SELECT 'client account', c.id::text, c.balance::text, coalesce(m.moved, 0)::text
			FROM ledger.customer_account c LEFT JOIN clients m ON m.customer_id = c.id
			WHERE c.balance + coalesce((SELECT sum(b.amount) FROM ledger.busy_amount b WHERE b.customer_id = c.id), 0)
				<> CASE WHEN c.credit_side THEN -coalesce(m.moved, 0) ELSE coalesce(m.moved, 0) END
		LIMIT 100`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Difference])
}
