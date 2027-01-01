// Package personal protects personal data: ID numbers, phone numbers, bank
// accounts and the like. In the database they are sealed with a key that only
// the Vault can open. On a screen, in a file and in a log their digits are
// hidden, unless somebody with the right asks for the full value.
package personal

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
)

// Text is a personal value in plain form. It lives only in memory: turning it
// into JSON or writing it to a log gives an error or hides it, so it cannot
// slip into an event, an audit line, an answer or a log by accident.
type Text struct{ value string }

func New(value string) Text { return Text{value} }

// Reveal gives the full value. Search for this word to find every place that
// uses one.
func (t Text) Reveal() string { return t.value }
func (t Text) IsEmpty() bool  { return t.value == "" }

// String hides all but the last digits, for a screen or an export.
func (t Text) String() string { return Hide(t.value, 4) }

func (t Text) MarshalJSON() ([]byte, error) {
	return nil, errors.New("personal: use Reveal, String or a sealed value")
}
func (t Text) LogValue() slog.Value       { return slog.StringValue("hidden") }
func (t Text) Format(s fmt.State, _ rune) { fmt.Fprint(s, t.String()) }

// Hide keeps the last letters and digits and shows a dot for each one before.
// A short value is hidden completely, because most of it would show.
func Hide(value string, keep int) string {
	letters := []rune(value)
	if len(letters) < keep*2 {
		return strings.Repeat("•", len(letters))
	}
	for i := range len(letters) - keep {
		if letters[i] != ' ' && letters[i] != '-' && letters[i] != '+' {
			letters[i] = '•'
		}
	}
	return string(letters)
}

// Vault is what this package needs from the Vault.
type Vault interface {
	NewKey(ctx context.Context, key string) (open []byte, closed string, err error)
	OpenKey(ctx context.Context, key, closed string) ([]byte, error)
}

type purpose string

const (
	seal   purpose = "seal"
	search purpose = "search"
)

// AddKey makes a new version of both keys for new values. Old values keep the
// number of their version and still open.
//
// The key for searching gets a new version only the first time, because all
// phone numbers would have to be calculated again before one could be found.
func AddKey(ctx context.Context, tx pgx.Tx, v Vault, vaultKey string) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310003)`); err != nil {
		return 0, err
	}
	version := 0
	for _, p := range []purpose{seal, search} {
		var last int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM platform.data_key WHERE purpose = $1`, p).
			Scan(&last); err != nil {
			return 0, err
		}
		if p == search && last > 0 {
			continue
		}
		_, closed, err := v.NewKey(ctx, vaultKey)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.data_key (purpose, version, closed) VALUES ($1, $2, $3)`,
			p, last+1, closed); err != nil {
			return 0, err
		}
		if p == seal {
			version = last + 1
		}
	}
	return version, nil
}

// Keys holds the open keys of one institution in memory.
type Keys struct {
	db       database.Querier
	vault    Vault
	vaultKey string

	mu     sync.RWMutex
	sealed map[int]cipher.AEAD
	newest int
	search []byte
	loaded time.Time
}

// Load opens all keys once. After this the Vault is not needed to read or
// write a value.
func Load(ctx context.Context, db database.Querier, v Vault, vaultKey string) (*Keys, error) {
	k := &Keys{db: db, vault: v, vaultKey: vaultKey, sealed: map[int]cipher.AEAD{}}
	return k, k.Refresh(ctx)
}

// Refresh takes over versions that were added since, for example by another
// server.
func (k *Keys) Refresh(ctx context.Context) error {
	rows, err := k.db.Query(ctx, `SELECT purpose, version, closed FROM platform.data_key ORDER BY version`)
	if err != nil {
		return err
	}
	type row struct {
		Purpose purpose
		Version int
		Closed  string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return err
	}
	for _, r := range list {
		k.mu.RLock()
		_, known := k.sealed[r.Version]
		known = known && r.Purpose == seal || r.Purpose == search && k.search != nil
		k.mu.RUnlock()
		if known {
			continue
		}
		open, err := k.vault.OpenKey(ctx, k.vaultKey, r.Closed)
		if err != nil {
			return err
		}
		if len(open) != 32 {
			return errors.New("personal: a data key has the wrong length")
		}
		k.mu.Lock()
		if r.Purpose == search {
			k.search = open
		} else {
			block, err := aes.NewCipher(open)
			if err != nil {
				k.mu.Unlock()
				return err
			}
			aead, err := cipher.NewGCM(block)
			if err != nil {
				k.mu.Unlock()
				return err
			}
			k.sealed[r.Version] = aead
			k.newest = max(k.newest, r.Version)
		}
		k.mu.Unlock()
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.loaded = time.Now()
	if k.newest == 0 || k.search == nil {
		return errors.New("personal: this database has no data keys yet")
	}
	return nil
}

// Seal closes a value for one place, such as "clients.person.phone" and the
// number of the record. The place is part of the seal: a value that somebody
// copies to another record or column does not open there.
//
// The result starts with the version of the key.
func (k *Keys) Seal(place, record string, t Text) ([]byte, error) {
	return k.SealFile(place, record, []byte(t.value))
}

// SealFile closes the content of a photo or a paper in the same way.
func (k *Keys) SealFile(place, record string, content []byte) ([]byte, error) {
	k.mu.RLock()
	aead, version := k.sealed[k.newest], k.newest
	k.mu.RUnlock()
	out := make([]byte, 4+aead.NonceSize(), 4+aead.NonceSize()+len(content)+aead.Overhead())
	binary.BigEndian.PutUint32(out, uint32(version))
	if _, err := rand.Read(out[4:]); err != nil {
		return nil, err
	}
	return aead.Seal(out, out[4:], content, []byte(place+"\x00"+record)), nil
}

var ErrSeal = errors.New("personal: this value was changed or belongs to another record")

func (k *Keys) Open(ctx context.Context, place, record string, sealed []byte) (Text, error) {
	plain, err := k.OpenFile(ctx, place, record, sealed)
	return Text{string(plain)}, err
}

func (k *Keys) OpenFile(ctx context.Context, place, record string, sealed []byte) ([]byte, error) {
	if len(sealed) < 4+12+16 {
		return nil, ErrSeal
	}
	version := int(binary.BigEndian.Uint32(sealed))
	k.mu.RLock()
	aead := k.sealed[version]
	k.mu.RUnlock()
	if aead == nil {
		if err := k.Refresh(ctx); err != nil {
			return nil, err
		}
		k.mu.RLock()
		aead = k.sealed[version]
		k.mu.RUnlock()
		if aead == nil {
			return nil, ErrSeal
		}
	}
	plain, err := aead.Open(nil, sealed[4:16], sealed[16:], []byte(place+"\x00"+record))
	if err != nil {
		return nil, ErrSeal
	}
	return plain, nil
}

// SearchValue lets staff find a value without opening all of them. The same
// value in the same kind of field always gives the same result, and without
// the key nobody can calculate it, not even for a short phone number.
//
// Bring the value into one form first, for example +251911234567.
func (k *Keys) SearchValue(field, value string) []byte {
	k.mu.RLock()
	defer k.mu.RUnlock()
	h := hmac.New(sha256.New, k.search)
	h.Write([]byte(field + "\x00" + value))
	return h.Sum(nil)
}

// Fingerprint recognises a request that is sent again.
func (k *Keys) Fingerprint(content []byte) []byte {
	return k.SearchValue("platform.request", string(content))
}
