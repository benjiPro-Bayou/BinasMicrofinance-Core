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
// currency, the kept totals against the lines, and the balances of the client
// accounts against their account in the ledger.
func Check(ctx context.Context, q database.Querier) ([]Difference, error) {
	rows, err := q.Query(ctx, `
		WITH lines AS (
			SELECT account_id, office_id, currency, sum(debit) AS debit, sum(credit) AS credit FROM ledger.line GROUP BY 1, 2, 3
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
		SELECT 'total', concat_ws(' ', account_id, office_id, currency), l.debit || ' ' || l.credit, k.debit || ' ' || k.credit
			FROM lines l FULL JOIN kept k USING (account_id, office_id, currency) WHERE (l.debit, l.credit) IS DISTINCT FROM (k.debit, k.credit)
		UNION ALL
		SELECT 'days', concat_ws(' ', account_id, office_id, currency), l.debit || ' ' || l.credit, d.debit || ' ' || d.credit
			FROM lines l FULL JOIN days d USING (account_id, office_id, currency) WHERE (l.debit, l.credit) IS DISTINCT FROM (d.debit, d.credit)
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
