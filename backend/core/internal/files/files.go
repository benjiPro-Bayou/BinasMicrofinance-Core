// Package files keeps photos and papers. The content is sealed before it goes
// to the file storage. A file belongs to nobody until a form that names it is
// approved.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // so that a photo can be read
	_ "image/png"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/storage"
)

const (
	largest = 10 << 20
	// More pixels than this make a browser stop.
	mostPixels = 60_000_000
	mostADay   = 300 // loose files of one user
	keepLoose  = 100 // days; every request is answered or over by then
	place      = "files.file"
)

func Actions() []action.Definition {
	return []action.Definition{{Name: "files.file.add", Kind: action.Own, Text: "Upload photos and papers for the own forms"}}
}

type Module struct {
	// Storage opens the place for the files of an institution, or gives
	// nothing when its settings have none.
	Storage func(ctx context.Context, i *program.Institution) (*storage.Bucket, error)
}

func wrong(code, message string) error {
	return httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: code, Message: message, Field: "file"}
}

func (m Module) open(ctx context.Context, i *program.Institution) (*storage.Bucket, error) {
	b, err := m.Storage(ctx, i)
	if err == nil && b == nil {
		err = httpapi.Problem{Status: http.StatusServiceUnavailable, Code: "no_file_storage", Message: "this system has no place for photos and papers yet"}
	}
	return b, err
}

// lies says where a file lies in the storage. The folders keep each folder
// small, because some storages are slow with millions of files in one.
func lies(id uuid.UUID) string {
	return fmt.Sprintf("%x/%x/%s", id[14], id[15], id)
}

// typeOf looks at the content. The name of a file can say anything.
func typeOf(content []byte) (coreapi.FileType, error) {
	switch {
	case bytes.HasPrefix(content, []byte("%PDF-")):
		return coreapi.FilePDF, nil
	case bytes.HasPrefix(content, []byte("\xff\xd8\xff")), bytes.HasPrefix(content, []byte("\x89PNG\r\n\x1a\n")):
		size, format, err := image.DecodeConfig(bytes.NewReader(content))
		if err != nil {
			return "", wrong("file_wrong", "this picture is damaged")
		}
		if size.Width < 1 || size.Height < 1 || size.Width > mostPixels/size.Height {
			return "", wrong("file_too_large", "this picture has too many pixels")
		}
		if format == "png" {
			return coreapi.FilePNG, nil
		}
		return coreapi.FileJPEG, nil
	}
	return "", wrong("file_type", "only JPG, PNG and PDF files are taken")
}

// Upload keeps a file of a user until a form names it.
func (m Module) Upload(ctx context.Context, i *program.Institution, user uuid.UUID, name string, in io.Reader) (out coreapi.File, err error) {
	bucket, err := m.open(ctx, i)
	if err != nil {
		return out, err
	}
	content, err := io.ReadAll(io.LimitReader(in, largest+1))
	if err != nil {
		return out, httpapi.Problem{Status: http.StatusBadRequest, Code: "not_readable", Message: "the file did not arrive completely"}
	}
	if len(content) > largest {
		return out, wrong("file_too_large", "a file has at most 10 MB")
	}
	out = coreapi.File{Name: CleanName(name), Size: len(content)}
	if out.Type, err = typeOf(content); err != nil {
		return out, err
	}
	var today int
	if err := i.Pool.QueryRow(ctx, `SELECT count(*) FROM files.file WHERE user_id = $1 AND record_id IS NULL AND uploaded_at > now() - interval '1 day'`, user).Scan(&today); err != nil {
		return out, err
	}
	if today >= mostADay {
		return out, httpapi.Problem{Status: http.StatusTooManyRequests, Code: "too_many_files", Message: "you uploaded very many files today that no form uses"}
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	if out.Id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	sealed, err := keys.SealFile(place, out.Id.String(), content)
	if err != nil {
		return out, err
	}
	// First the line, then the content: a content without a line would lie
	// there for ever.
	hash := sha256.Sum256(content)
	if err := i.Pool.QueryRow(ctx, `INSERT INTO files.file (id, name, type, size, hash, user_id) VALUES ($1, $2, $3, $4, $5, $6) RETURNING uploaded_at`,
		out.Id, out.Name, out.Type, out.Size, hash[:], user).Scan(&out.UploadedAt); err != nil {
		return out, err
	}
	if err := bucket.Save(ctx, lies(out.Id), sealed); err != nil {
		_, undone := i.Pool.Exec(context.WithoutCancel(ctx), `DELETE FROM files.file WHERE id = $1`, out.Id)
		return out, errors.Join(err, undone)
	}
	return out, nil
}

// CleanName takes the folder and unreadable signs off the name of a file.
func CleanName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.ToValidUTF8(name, ""), `\`, "/"))
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:])
	}
	if name == "" || name == "." || name == "/" {
		return "file"
	}
	return name
}

// Own gives a file that no record has yet, to the one who uploaded it.
func (m Module) Own(ctx context.Context, i *program.Institution, user, id uuid.UUID) (io.Reader, int64, error) {
	var own bool
	if err := i.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM files.file WHERE id = $1 AND user_id = $2 AND record_id IS NULL)`, id, user).Scan(&own); err != nil {
		return nil, 0, err
	}
	if !own {
		return nil, 0, record.NotFound
	}
	return m.Read(ctx, i, id)
}

// Read gives the content of a file. The caller has checked that the user may
// see it.
func (m Module) Read(ctx context.Context, i *program.Institution, id uuid.UUID) (io.Reader, int64, error) {
	bucket, err := m.open(ctx, i)
	if err != nil {
		return nil, 0, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, 0, err
	}
	sealed, err := bucket.Load(ctx, lies(id))
	if err != nil {
		return nil, 0, err
	}
	content, err := keys.OpenFile(ctx, place, id.String(), sealed)
	return bytes.NewReader(content), int64(len(content)), err
}

// Attach gives files to a record. Each one must be new and uploaded by the
// person who makes the change; files that the record has already stay.
func Attach(ctx context.Context, tx pgx.Tx, c change.Record, field, recordType string, id uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	if len(slices.CompactFunc(slices.SortedFunc(slices.Values(ids), byID), func(a, b uuid.UUID) bool { return a == b })) != len(ids) {
		return httpapi.Wrong(field, "row_twice", "the same file is there twice")
	}
	done, err := tx.Exec(ctx, `
		UPDATE files.file SET record_type = $1, record_id = $2, change_id = $3
		WHERE id = ANY($4) AND record_id IS NULL AND user_id = $5`, recordType, id, c.ID, ids, c.Actor.ID)
	if err != nil {
		return err
	}
	if int(done.RowsAffected()) == len(ids) {
		return nil
	}
	var there int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM files.file WHERE id = ANY($1) AND record_type = $2 AND record_id = $3`, ids, recordType, id).Scan(&there); err != nil {
		return err
	}
	if there != len(ids) {
		return httpapi.Wrong(field, "file_missing", "a file is not there any more; upload it again")
	}
	return nil
}

func byID(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }

// Move gives all files of a record to another one, when two are joined.
func Move(ctx context.Context, tx pgx.Tx, recordType string, from, to uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE files.file SET record_id = $3 WHERE record_type = $1 AND record_id = $2`, recordType, from, to)
	return err
}

// Facts tells what is known of these files.
func Facts(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]coreapi.File, error) {
	rows, err := q.Query(ctx, `SELECT id, name, type, size, uploaded_at FROM files.file WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]coreapi.File{}
	var f coreapi.File
	_, err = pgx.ForEachRow(rows, []any{&f.Id, &f.Name, &f.Type, &f.Size, &f.UploadedAt}, func() error { out[f.Id] = f; return nil })
	return out, err
}

// Belongs says whether a record has a file.
func Belongs(ctx context.Context, q database.Querier, recordType string, id, file uuid.UUID) (yes bool, err error) {
	return yes, q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM files.file WHERE id = $1 AND record_type = $2 AND record_id = $3)`, file, recordType, id).Scan(&yes)
}

// Names gives the names of the files among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM files.file WHERE id = ANY($1)`, ids)
}

// Forget removes files that no form ever used, some at a time.
func (m Module) Forget(ctx context.Context, i *program.Institution) error {
	for {
		found := 0
		err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				SELECT id FROM files.file WHERE record_id IS NULL AND uploaded_at < now() - make_interval(days => $1)
				ORDER BY uploaded_at LIMIT 50 FOR UPDATE SKIP LOCKED`, keepLoose)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if found = len(ids); err != nil || found == 0 {
				return err
			}
			bucket, err := m.open(ctx, i)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if err := bucket.Remove(ctx, lies(id)); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `DELETE FROM files.file WHERE id = ANY($1)`, ids)
			return err
		})
		if err != nil || found == 0 {
			return err
		}
	}
}
