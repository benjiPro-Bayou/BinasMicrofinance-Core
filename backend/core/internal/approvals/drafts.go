package approvals

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

const (
	draftPlace = "approvals.draft.content"
	mostDrafts = 100 // of one user
	keepDrafts = 30  // days after it was saved last
)

const draftColumns = `SELECT id, kind, title, version, saved_at FROM approvals.draft WHERE user_id = $1`

func scanDraft(r pgx.CollectableRow) (d coreapi.Draft, err error) {
	return d, r.Scan(&d.Id, &d.Kind, &d.Title, &d.Version, &d.SavedAt)
}

// Drafts gives the forms that a user has not sent yet.
func Drafts(ctx context.Context, q database.Querier, user uuid.UUID, kind *string) (out coreapi.DraftList, err error) {
	rows, err := q.Query(ctx, draftColumns+` AND ($2::text IS NULL OR kind = $2) ORDER BY saved_at DESC`, user, kind)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.AppendRows([]coreapi.Draft{}, rows, scanDraft)
	return out, err
}

func Draft(ctx context.Context, i *program.Institution, user, id uuid.UUID) (out coreapi.DraftFull, err error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	rows, err := i.Pool.Query(ctx, draftColumns+` AND id = $2`, user, id)
	if err != nil {
		return out, err
	}
	if out.Draft, err = pgx.CollectExactlyOneRow(rows, scanDraft); errors.Is(err, pgx.ErrNoRows) {
		return out, record.NotFound
	} else if err != nil {
		return out, err
	}
	var sealed []byte
	if err := i.Pool.QueryRow(ctx, `SELECT content FROM approvals.draft WHERE id = $1`, id).Scan(&sealed); err != nil {
		return out, err
	}
	text, err := keys.Open(ctx, draftPlace, id.String(), sealed)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(text.Reveal()), &out.Content)
}

// SaveDraft keeps a form as it is. It is not a change of a record, so it has
// no line in the audit trail.
func SaveDraft(ctx context.Context, i *program.Institution, user, id uuid.UUID, in coreapi.DraftInput) (coreapi.Saved, error) {
	out := coreapi.Saved{Version: in.Version + 1}
	if err := errors.Join(record.NewID(id, in.Version), record.Texts(map[string]*string{"title": &in.Title})); err != nil {
		return out, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	text, err := json.Marshal(in.Content)
	if err != nil {
		return out, err
	}
	sealed, err := keys.Seal(draftPlace, id.String(), personal.New(string(text)))
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if in.Version == 0 {
			var has int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM approvals.draft WHERE user_id = $1`, user).Scan(&has); err != nil {
				return err
			}
			if has >= mostDrafts {
				return problem(http.StatusConflict, "too_many_drafts", "you have 100 saved forms; send or remove one first")
			}
		}
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO approvals.draft (id, user_id, kind, title, content, version) VALUES ($1, $2, $3, $4, $5, $6::integer + 1) ON CONFLICT DO NOTHING`,
			`UPDATE approvals.draft SET title = $4, content = $5, version = version + 1, saved_at = clock_timestamp() WHERE id = $1 AND user_id = $2 AND kind = $3 AND version = $6`,
			id, user, in.Kind, in.Title, sealed)
	})
	if errors.Is(err, record.ErrVersion) {
		err = record.Changed
	}
	return out, err
}

func RemoveDraft(ctx context.Context, q database.Querier, user, id uuid.UUID) error {
	done, err := q.Exec(ctx, `DELETE FROM approvals.draft WHERE id = $1 AND user_id = $2`, id, user)
	if err == nil && done.RowsAffected() == 0 {
		return record.NotFound
	}
	return err
}

// ForgetDrafts removes what nobody went on with.
func ForgetDrafts(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE FROM approvals.draft WHERE saved_at < now() - make_interval(days => $1)`, keepDrafts)
	return err
}
