package audit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Signer signs with a key that nobody can take out of the Vault. Somebody who
// can change the whole database can still not make a batch that fits.
type Signer func(ctx context.Context, content []byte) (string, error)

// Verifier checks a signature with the public key.
type Verifier interface {
	Verify(content []byte, signature string) bool
}

const method = 1

// Batch closes a range of lines. The lines of all transactions from From up to
// and without To belong to it.
type Batch struct {
	Number       int64     `json:"number"`
	From         string    `json:"from_transaction"`
	To           string    `json:"to_transaction"`
	Lines        int64     `json:"lines"`
	LinesHash    []byte    `json:"lines_hash"`
	PreviousHash []byte    `json:"previous_hash"`
	Method       int       `json:"method"`
	ClosedAt     time.Time `json:"closed_at"`
	Hash         []byte    `json:"hash"`
	Signature    string    `json:"signature"`
}

const batchColumns = `number, from_transaction::text, to_transaction::text, lines, lines_hash, previous_hash,
	method, closed_at, hash, signature`

func (b Batch) calculate() []byte {
	h := sha256.New()
	fmt.Fprintf(h, "binas audit batch %d|%d|%s|%s|%d|%x|%x|%s", b.Method, b.Number, b.From, b.To, b.Lines,
		b.LinesHash, b.PreviousHash, b.ClosedAt.UTC().Format("2006-01-02T15:04:05.000000Z"))
	return h.Sum(nil)
}

// CloseBatch closes all finished lines since the last batch. It gives nil
// when there are none. A line of a transaction that is still running goes into
// a later batch.
func CloseBatch(ctx context.Context, pool *pgxpool.Pool, sign Signer) (*Batch, error) {
	var b *Batch
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310004)`); err != nil {
			return err
		}
		n := Batch{Number: 1, From: "0", PreviousHash: make([]byte, 32), Method: method}
		var last Batch
		err := tx.QueryRow(ctx, `SELECT number, to_transaction::text, hash FROM platform.audit_batch
			ORDER BY number DESC LIMIT 1`).Scan(&last.Number, &last.To, &last.Hash)
		if err == nil {
			n.Number, n.From, n.PreviousHash = last.Number+1, last.To, last.Hash
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT pg_snapshot_xmin(pg_current_snapshot())::text, date_trunc('microseconds', clock_timestamp())`).
			Scan(&n.To, &n.ClosedAt); err != nil {
			return err
		}
		if n.From == n.To {
			return nil
		}
		if err := tx.QueryRow(ctx, `SELECT lines, lines_hash FROM platform.audit_lines_hash_1($1::text::xid8, $2::text::xid8)`,
			n.From, n.To).Scan(&n.Lines, &n.LinesHash); err != nil {
			return err
		}
		if n.Lines == 0 {
			return nil
		}
		n.Hash = n.calculate()
		if n.Signature, err = sign(ctx, n.Hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO platform.audit_batch (number, from_transaction, to_transaction, lines, lines_hash, previous_hash,
				method, closed_at, hash, signature)
			VALUES ($1, $2::text::xid8, $3::text::xid8, $4, $5, $6, $7, $8, $9, $10)`,
			n.Number, n.From, n.To, n.Lines, n.LinesHash, n.PreviousHash, n.Method, n.ClosedAt, n.Hash, n.Signature); err != nil {
			return err
		}
		b = &n
		return nil
	})
	return b, err
}

// Problem is something the check found.
type Problem struct {
	Batch int64  `json:"batch,omitempty"`
	Text  string `json:"text"`
}

// Result of a check. Tries are refused attempts to change protected records.
type Result struct {
	LastBatch int64
	Lines     int64
	Problems  []Problem
	Tries     []Try
}

type Try struct {
	At   time.Time `json:"at"`
	User string    `json:"user"`
	Text string    `json:"text"`
}

// Check goes through the whole chain of batches. For the batches that deep
// names, it also calculates the hash of the lines again.
func Check(ctx context.Context, pool *pgxpool.Pool, v Verifier, deep func(Batch) bool) (Result, error) {
	var r Result
	add := func(n int64, format string, a ...any) {
		r.Problems = append(r.Problems, Problem{n, fmt.Sprintf(format, a...)})
	}
	previous := Batch{To: "0", Hash: make([]byte, 32)}
	for {
		rows, err := pool.Query(ctx, `SELECT `+batchColumns+` FROM platform.audit_batch WHERE number > $1 ORDER BY number LIMIT 1000`,
			previous.Number)
		if err != nil {
			return r, err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Batch])
		if err != nil {
			return r, err
		}
		for _, b := range list {
			switch {
			case b.Number != previous.Number+1:
				add(b.Number, "batches %d to %d are missing", previous.Number+1, b.Number-1)
			case string(b.PreviousHash) != string(previous.Hash) || b.From != previous.To:
				add(b.Number, "does not follow the batch before it")
			}
			if string(b.calculate()) != string(b.Hash) {
				add(b.Number, "was changed")
			} else if !v.Verify(b.Hash, b.Signature) {
				add(b.Number, "the signature is wrong")
			}
			if deep(b) {
				var lines int64
				var hash []byte
				if err := pool.QueryRow(ctx, `SELECT lines, lines_hash FROM platform.audit_lines_hash_1($1::text::xid8, $2::text::xid8)`,
					b.From, b.To).Scan(&lines, &hash); err != nil {
					return r, err
				}
				if lines != b.Lines {
					add(b.Number, "has %s lines, but had %s", strconv.FormatInt(lines, 10), strconv.FormatInt(b.Lines, 10))
				} else if string(hash) != string(b.LinesHash) {
					add(b.Number, "a line was changed")
				}
				r.Lines += lines
			}
			previous = b
		}
		if len(list) < 1000 {
			break
		}
	}
	r.LastBatch = previous.Number
	// A cut off end leaves a chain that fits. The daily copy knows better.
	var copied *int64
	if err := pool.QueryRow(ctx, `SELECT max(last_batch) FROM platform.audit_copy`).Scan(&copied); err != nil {
		return r, err
	}
	if copied != nil && *copied > previous.Number {
		add(*copied, "is in the daily copy but not here")
	}
	return r, nil
}

// FindTries reads the log of the database server for refused attempts since a
// moment. The attempt itself is undone completely, so nothing else keeps it.
func FindTries(ctx context.Context, pool *pgxpool.Pool, since time.Time) ([]Try, error) {
	rows, err := pool.Query(ctx, `SELECT tried_at, user_name, message FROM server_log.refused_tries($1)`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Try])
}

// Save keeps the result of a check.
func Save(ctx context.Context, pool *pgxpool.Pool, r Result) error {
	problems, tries := r.Problems, r.Tries
	if problems == nil {
		problems = []Problem{}
	}
	if tries == nil {
		tries = []Try{}
	}
	_, err := pool.Exec(ctx, `INSERT INTO platform.audit_check (last_batch, lines, problems, tries) VALUES ($1, $2, $3, $4)`,
		r.LastBatch, r.Lines, problems, tries)
	return err
}
