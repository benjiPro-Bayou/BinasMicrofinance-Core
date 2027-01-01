// Package settings keeps what a client chose for the own app, and the last
// thing that the core said about the institution.
package settings

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/inside"
)

func Of(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID) (s clientapi.Settings, err error) {
	err = pool.QueryRow(ctx, `SELECT language, look, hide_amounts FROM settings.client WHERE client_id = $1`, client).Scan(&s.Language, &s.Look, &s.HideAmounts)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return s, err
}

// Save changes what is given and leaves the rest.
func Save(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, s clientapi.Settings) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO settings.client AS c (client_id, language, look, hide_amounts) VALUES ($1, $2, $3, $4)
		ON CONFLICT (client_id) DO UPDATE SET language = coalesce($2, c.language), look = coalesce($3, c.look), hide_amounts = coalesce($4, c.hide_amounts), changed_at = clock_timestamp()`,
		client, s.Language, s.Look, s.HideAmounts)
	return err
}

// Keep remembers what the core said about the institution.
func Keep(ctx context.Context, pool *pgxpool.Pool, s inside.PhoneStart) error {
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `INSERT INTO settings.start (content) VALUES ($1) ON CONFLICT (one) DO UPDATE SET content = excluded.content, told_at = clock_timestamp()`, text)
	return err
}

// Kept is what the core said last.
func Kept(ctx context.Context, pool *pgxpool.Pool) (s inside.PhoneStart, err error) {
	var text []byte
	if err = pool.QueryRow(ctx, `SELECT content FROM settings.start`).Scan(&text); err == nil {
		err = json.Unmarshal(text, &s)
	}
	return s, err
}
