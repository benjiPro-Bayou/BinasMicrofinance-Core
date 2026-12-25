package clients

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
)

// Some is a part of the active clients of some offices.
type Some struct {
	Offices   []uuid.UUID
	Companies bool
	Level     int         // 0 for every level
	Among     []uuid.UUID // only these, when it is not nothing
}

func (s Some) where() where {
	w := where{parts: []string{`c.status = 'active'`, `c.kind <> 'center'`}}
	w.and(`c.office_id = ANY(?)`, s.Offices)
	if s.Companies {
		w.parts = append(w.parts, `c.kind = 'company'`)
	}
	if s.Level > 0 {
		w.and(`c.level = ?`, s.Level)
	}
	if s.Among != nil {
		w.and(`c.id = ANY(?)`, s.Among)
	}
	return w
}

// Count says how many there are.
func (s Some) Count(ctx context.Context, q database.Querier) (n int, err error) {
	w := s.where()
	return n, q.QueryRow(ctx, `SELECT count(*) FROM clients.client c `+w.text(), w.args...).Scan(&n)
}

// After gives them by their key, so that long work can go on where it was.
func (s Some) After(ctx context.Context, q database.Querier, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	w := s.where()
	w.and(`c.id > ?`, after)
	rows, err := q.Query(ctx, `SELECT c.id FROM clients.client c `+w.text()+` ORDER BY c.id LIMIT `+strconv.Itoa(limit), w.args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Find gives the clients whom somebody means with a name or a whole number.
func Find(ctx context.Context, q database.Querier, text string) ([]uuid.UUID, error) {
	text = strings.TrimSpace(text)
	if !strings.ContainsFunc(text, unicode.IsDigit) {
		return Named(ctx, q, text, 200)
	}
	found, err := numbers.Find(ctx, q, text)
	if err != nil {
		return nil, err
	}
	out := []uuid.UUID{}
	for _, f := range found {
		if f.Kind == coreapi.NumberClient || f.Kind == coreapi.NumberCompany {
			out = append(out, f.Record)
		}
	}
	return out, nil
}
