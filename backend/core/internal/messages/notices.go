package messages

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// Notify puts a message into the inbox that a user has in the portal, with
// the same text as the SMS or email.
func (m *Module) Notify(ctx context.Context, tx pgx.Tx, user uuid.UUID, language, kind string, values map[string]string) error {
	k, known := m.find(kind)
	if !known {
		return fmt.Errorf("messages: %q does not exist", kind)
	}
	r, err := m.rule(ctx, tx, k)
	if err != nil {
		return err
	}
	_, main, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(r.texts, func(t coreapi.MessageText) bool { return t.Language == language })
	if at < 0 {
		at = max(0, slices.IndexFunc(r.texts, func(t coreapi.MessageText) bool { return t.Language == main }))
	}
	fill := func(text string) string {
		return inBrackets.ReplaceAllStringFunc(text, func(f string) string { return values[f[1:len(f)-1]] })
	}
	_, err = tx.Exec(ctx, `INSERT INTO messages.notice (user_id, kind, title, text) VALUES ($1, $2, $3, $4)`,
		user, kind, fill(r.texts[at].Title), fill(r.texts[at].Body))
	return err
}

const noticesPerPage = 25

func Notices(ctx context.Context, q database.Querier, user uuid.UUID, after *string) (coreapi.NoticeList, error) {
	_, before, err := listing.ReadCursor(after)
	if err != nil {
		return coreapi.NoticeList{}, err
	}
	rows, err := q.Query(ctx, `
		SELECT id, title, text, created_at, read_at IS NOT NULL FROM messages.notice
		WHERE user_id = $1 AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, user, before, noticesPerPage+1)
	if err != nil {
		return coreapi.NoticeList{}, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (n coreapi.Notice, err error) {
		return n, r.Scan(&n.Id, &n.Title, &n.Text, &n.CreatedAt, &n.Read)
	})
	answer := coreapi.NoticeList{Items: list}
	if len(list) > noticesPerPage {
		answer.Items = list[:noticesPerPage]
		answer.Next = listing.Cursor{ID: list[noticesPerPage-1].Id}.Text()
	}
	return answer, err
}

// Unread counts to 100 at most.
func Unread(ctx context.Context, q database.Querier, user uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM messages.notice WHERE user_id = $1 AND read_at IS NULL LIMIT 100) x`, user).Scan(&n)
}

func ReadNotices(ctx context.Context, q database.Querier, user uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE messages.notice SET read_at = clock_timestamp() WHERE user_id = $1 AND read_at IS NULL`, user)
	return err
}
