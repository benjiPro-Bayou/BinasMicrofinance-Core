package delivery

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/inside"
)

// Filter of the delivery report. Empty fields take everything.
type Filter struct {
	Before     uuid.UUID
	Kind       string
	Connection string
	State      string
}

const pageOf = 50

// Report gives the newest messages first.
func (s *Service) Report(ctx context.Context, f Filter) (inside.Deliveries, error) {
	if f.Before == uuid.Nil {
		f.Before = uuid.Max
	}
	rows, err := s.in.Pool.Query(ctx, `
		SELECT id, kind, shown_to, connection, second, state, problem, created_at, sent_at, delivered_at, coalesce(test_text, '')
		FROM delivery.sending
		WHERE id < $1 AND ($2 = '' OR kind = $2) AND ($3 = '' OR connection = $3) AND ($4 = '' OR state = $4)
		ORDER BY id DESC LIMIT $5`, f.Before, f.Kind, f.Connection, f.State, pageOf+1)
	if err != nil {
		return inside.Deliveries{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[inside.Delivery])
	if err != nil {
		return inside.Deliveries{}, err
	}
	answer := inside.Deliveries{Items: list}
	if len(list) > pageOf {
		answer.Items, answer.More = list[:pageOf], true
	}
	return answer, nil
}

// Count counts the messages of today. With millions of messages this takes a
// moment, so one answer is good for a minute.
func (s *Service) Count(ctx context.Context) (inside.DayCount, error) {
	s.countMu.Lock()
	defer s.countMu.Unlock()
	if time.Since(s.counted) < time.Minute && !s.cfg.TestSender {
		return s.count, nil
	}
	zone, err := time.LoadLocation(s.now().TimeZone)
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	var c inside.DayCount
	err = s.in.Pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE state IN ('sent', 'delivered')), count(*) FILTER (WHERE state = 'delivered'),
			count(*) FILTER (WHERE second), count(*) FILTER (WHERE state = 'failed')
		FROM delivery.sending WHERE id >= platform.first_key_of($1)`, midnight).Scan(&c.Sent, &c.Delivered, &c.Second, &c.Failed)
	if err == nil {
		s.count, s.counted = c, time.Now()
	}
	return c, err
}

// Parts makes the tables for the coming weeks and removes what is past its
// time. This program has no day end that could do it.
func (s *Service) Parts(ctx context.Context) error {
	if _, err := s.in.Pool.Exec(ctx, `SELECT platform.add_parts(120)`); err != nil {
		return err
	}
	_, err := s.in.Pool.Exec(ctx, `SELECT platform.remove_old_parts()`)
	return err
}

// CountBulk counts how the SMS and emails of messages to many people stand.
func (s *Service) CountBulk(ctx context.Context, ids []uuid.UUID) ([]inside.BulkCount, error) {
	rows, err := s.in.Pool.Query(ctx, `SELECT bulk_id, connection, state, count(*) FROM delivery.sending WHERE bulk_id = ANY($1) AND connection <> 'none' GROUP BY 1, 2, 3`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[inside.BulkCount])
}
