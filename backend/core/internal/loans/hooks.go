package loans

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/personal"
)

// joinLoans lets the loans go along with what happens to a client.
func joinLoans(c *clients.Module, g *groups.Module) {
	c.Holds = append(c.Holds, func(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error) {
		rows, err := q.Query(ctx, `
			SELECT 'the loan ' || number || ' runs' FROM loans.account WHERE client_id = $1 AND status = 'active'
			UNION ALL SELECT 'the loan ' || number || ' was paid with too much, which goes back to the client' FROM loans.account WHERE client_id = $1 AND status = 'closed' AND held > 0
			UNION ALL SELECT 'the client guarantees the loan ' || l.number FROM loans.guarantor g JOIN loans.account l ON l.application_id = g.application_id
			WHERE g.client_id = $1 AND g.answer = 'yes' AND l.status = 'active' ORDER BY 1 LIMIT 20`, client)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, w clients.Way) error {
		list, err := readLoans(ctx, tx, `WHERE a.client_id = $1 AND a.status = 'active' ORDER BY a.id FOR UPDATE`, client)
		if err != nil {
			return err
		}
		for _, l := range list {
			if err := l.goes(ctx, tx, r, w); err != nil {
				return err
			}
		}
		return write(ctx, tx, r, list...)
	})
	c.Assigned = append(c.Assigned, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, from, to *uuid.UUID) error {
		if from == nil || to == nil {
			return nil
		}
		list, err := readLoans(ctx, tx, `WHERE a.client_id = $1 AND a.officer_id = $2 AND a.status = 'active' ORDER BY a.id FOR UPDATE`, client, *from)
		if err != nil {
			return err
		}
		for _, l := range list {
			if err := organisation.OfficerFor(ctx, tx, "officer_id", *to, l.office); err != nil {
				return err
			}
			l.officer = *to
			l.version++
			if err := l.told(ctx, tx, r, "Another loan officer", map[string]any{"officer": *to}); err != nil {
				return err
			}
		}
		return write(ctx, tx, r, list...)
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, r change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE loans.account SET client_id = CASE WHEN client_id = $1 THEN $2 ELSE client_id END, group_id = CASE WHEN group_id = $1 THEN $2 ELSE group_id END, change_id = $3 WHERE client_id = $1 OR group_id = $1`, from, to, r.ID)
		return err
	})
	g.Bound = append(g.Bound, func(ctx context.Context, q database.Querier, group uuid.UUID, members []uuid.UUID) error {
		var number *string
		err := q.QueryRow(ctx, `SELECT min(number) FROM loans.account WHERE group_id = $1 AND client_id = ANY($2) AND status = 'active'`, group, members).Scan(&number)
		if err == nil && number != nil {
			err = problem("group_loan_open", fmt.Sprintf("a member still pays the loan %s of this group", *number))
		}
		return err
	})
}

// goes takes a loan to another office. What it earned until now stays in the
// books of the old one.
func (l *loan) goes(ctx context.Context, tx pgx.Tx, c change.Record, w clients.Way) error {
	if err := ledger.MoveCustomer(ctx, tx, c, l.id, w.To); err != nil {
		return err
	}
	from := l.office
	var ids []uuid.UUID
	for id := range l.booked {
		ids = append(ids, id)
	}
	income, err := ledger.Stays(ctx, tx, ids)
	if err != nil {
		return err
	}
	var lines []ledger.Line
	for _, id := range l.booked.order() {
		if id == l.control || income[id] {
			continue
		}
		here, err := l.line(id, l.booked[id].Neg())
		if err != nil {
			return err
		}
		there, err := l.line(id, l.booked[id])
		if err != nil {
			return err
		}
		here.Office, there.Office = from, w.To
		lines = append(lines, here, there)
	}
	if len(lines) > 0 {
		if _, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.office_move", SourceID: l.id, Office: w.To, Lines: lines}); err != nil {
			return err
		}
	}
	if l.office = w.To; w.Staff != nil {
		l.officer = *w.Staff
	}
	l.version++
	return l.told(ctx, tx, c, "Went to another office", map[string]any{"from": from, "to": w.To, "reason": w.Reason})
}
