package audit

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/platform/storage"
)

// The copy of a day is a compressed text file. For each batch it has one line
// with the batch and then the lines of the batch, exactly as they were hashed.
// It can be checked with nothing but the public key.

func copyName(day time.Time) string {
	return "audit/" + day.Format("2006/01/2006-01-02") + ".jsonl.gz"
}

// CopyDays copies every finished day that has no copy yet and gives the
// number of days. A day is a day in UTC and ends at midnight.
func CopyDays(ctx context.Context, pool *pgxpool.Pool, bucket *storage.Bucket, keepDays int, now time.Time) (int, error) {
	today := now.UTC().Truncate(24 * time.Hour)
	for days := 0; ; days++ {
		var first, last, lines int64
		var day time.Time
		err := pool.QueryRow(ctx, `
			WITH next AS (
				SELECT (closed_at AT TIME ZONE 'UTC')::date AS day FROM platform.audit_batch
				WHERE number > (SELECT coalesce(max(last_batch), 0) FROM platform.audit_copy)
				ORDER BY number LIMIT 1)
			SELECT day, min(number), max(number), sum(lines)::bigint
			FROM next, platform.audit_batch
			WHERE number > (SELECT coalesce(max(last_batch), 0) FROM platform.audit_copy)
			  AND closed_at < (day + 1)::timestamp AT TIME ZONE 'UTC' AND day < $1::date
			GROUP BY day`, today.Format(time.DateOnly)).Scan(&day, &first, &last, &lines)
		if errors.Is(err, pgx.ErrNoRows) {
			return days, nil
		}
		if err != nil {
			return days, err
		}
		f, err := bucket.SaveLocked(ctx, copyName(day), now.AddDate(0, 0, keepDays), func(w io.Writer) error {
			return writeCopy(ctx, pool, w, first, last)
		})
		if err != nil {
			return days, fmt.Errorf("copy of %s: %w", day.Format(time.DateOnly), err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO platform.audit_copy (day, first_batch, last_batch, lines, object, version, sha256, locked_until)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			day, first, last, lines, f.Name, f.Version, f.SHA256, f.LockedUntil); err != nil {
			return days, err
		}
	}
}

func writeCopy(ctx context.Context, pool *pgxpool.Pool, w io.Writer, first, last int64) error {
	packed := gzip.NewWriter(w)
	out := bufio.NewWriterSize(packed, 1<<16)
	for n := first; n <= last; n++ {
		rows, err := pool.Query(ctx, `SELECT `+batchColumns+` FROM platform.audit_batch WHERE number = $1`, n)
		if err != nil {
			return err
		}
		b, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Batch])
		if err != nil {
			return fmt.Errorf("batch %d: %w", n, err)
		}
		head, err := json.Marshal(b)
		if err != nil {
			return err
		}
		_, _ = out.Write(append(head, '\n'))
		rows, err = pool.Query(ctx, `SELECT platform.audit_text_1(l) FROM platform.audit_line l
			WHERE transaction_id >= $1::text::xid8 AND transaction_id < $2::text::xid8 ORDER BY id`, b.From, b.To)
		if err != nil {
			return err
		}
		var line string
		if _, err := pgx.ForEachRow(rows, []any{&line}, func() error {
			_, err := out.WriteString(line + "\n")
			return err
		}); err != nil {
			return err
		}
	}
	if err := out.Flush(); err != nil {
		return err
	}
	return packed.Close()
}

// CheckCopy checks a copy without the database and gives its first and last
// batch and the number of lines.
func CheckCopy(r io.Reader, v Verifier) (first, last Batch, lines int64, err error) {
	unpacked, err := gzip.NewReader(r)
	if err != nil {
		return first, last, 0, err
	}
	in := bufio.NewReaderSize(unpacked, 1<<16)
	for {
		head, err := in.ReadBytes('\n')
		if err == io.EOF && len(head) == 0 {
			break
		}
		if err != nil {
			return first, last, lines, err
		}
		var b Batch
		if err := json.Unmarshal(head, &b); err != nil {
			return first, last, lines, err
		}
		hashes := sha256.New()
		for range b.Lines {
			line, err := in.ReadBytes('\n')
			if err != nil {
				return first, last, lines, fmt.Errorf("batch %d is cut off: %w", b.Number, err)
			}
			h := sha256.Sum256(bytes.TrimSuffix(line, []byte("\n")))
			hashes.Write(h[:])
		}
		if last.Number != 0 && (b.Number != last.Number+1 || !bytes.Equal(b.PreviousHash, last.Hash)) {
			return first, last, lines, fmt.Errorf("batch %d does not follow the batch before it", b.Number)
		}
		if !bytes.Equal(hashes.Sum(nil), b.LinesHash) || !bytes.Equal(b.calculate(), b.Hash) || !v.Verify(b.Hash, b.Signature) {
			return first, last, lines, fmt.Errorf("batch %d was changed", b.Number)
		}
		if first.Number == 0 {
			first = b
		}
		last = b
		lines += b.Lines
	}
	return first, last, lines, nil
}

// CheckCopies compares the storage with the notes in the database, and the
// newest copy with the batches. It finds a database whose end was cut off
// together with the notes about it.
func CheckCopies(ctx context.Context, pool *pgxpool.Pool, bucket *storage.Bucket, v Verifier) ([]Problem, error) {
	names, err := bucket.Names(ctx, "audit/")
	if err != nil {
		return nil, err
	}
	there := map[string]bool{}
	for _, n := range names {
		there[n] = true
	}
	rows, err := pool.Query(ctx, `SELECT object, version, sha256, locked_until, last_batch FROM platform.audit_copy ORDER BY day`)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	var newest storage.File
	var f storage.File
	var batch, last int64
	if _, err := pgx.ForEachRow(rows, []any{&f.Name, &f.Version, &f.SHA256, &f.LockedUntil, &batch}, func() error {
		// After its time a copy may be removed.
		if !there[f.Name] && time.Now().Before(f.LockedUntil) {
			problems = append(problems, Problem{batch, f.Name + " is missing in the storage"})
		}
		delete(there, f.Name)
		newest, last = f, batch
		return nil
	}); err != nil {
		return nil, err
	}
	for name := range there {
		problems = append(problems, Problem{0, name + " is in the storage but the database does not know it"})
	}
	if newest.Name == "" {
		return problems, nil
	}
	if err := bucket.Verify(ctx, newest); err != nil {
		return append(problems, Problem{last, newest.Name + ": " + err.Error()}), nil
	}
	reader, writer := io.Pipe()
	go func() { writer.CloseWithError(bucket.Read(ctx, newest, writer)) }()
	_, end, _, err := CheckCopy(reader, v)
	reader.Close()
	if err != nil {
		return append(problems, Problem{last, newest.Name + ": " + err.Error()}), nil
	}
	var hash []byte
	err = pool.QueryRow(ctx, `SELECT hash FROM platform.audit_batch WHERE number = $1`, end.Number).Scan(&hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if !bytes.Equal(hash, end.Hash) {
		problems = append(problems, Problem{end.Number, "differs from the daily copy"})
	}
	return problems, nil
}
