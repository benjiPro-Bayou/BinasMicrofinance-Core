package access

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

// The slow form of a password: Argon2id with 32 MiB, three rounds. A copy of
// the database alone is of no use to guess passwords, because the password is
// first mixed with a key that only the Vault opens.
const (
	hashMemory = 32 << 10 // KiB
	hashRounds = 3
	saltLength = 16
	hashLength = 32
)

const ofPassword = "access.password"

// hashing keeps the number of slow calculations at a time small, so that many
// tries at once do not fill the memory of the server.
type hashing chan struct{}

func (h hashing) slow(ctx context.Context, keys *personal.Keys, what, password string, salt []byte) ([]byte, error) {
	select {
	case h <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-h }()
	return argon2.IDKey(keys.SearchValue(what, password), salt, hashRounds, hashMemory, 1, hashLength), nil
}

func (h hashing) make(ctx context.Context, keys *personal.Keys, password string) (string, error) {
	return h.makeFor(ctx, keys, ofPassword, password)
}

func (h hashing) makeFor(ctx context.Context, keys *personal.Keys, what, password string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum, err := h.slow(ctx, keys, what, password, salt)
	if err != nil {
		return "", err
	}
	e := base64.RawStdEncoding
	return fmt.Sprintf("1$%s$%s", e.EncodeToString(salt), e.EncodeToString(sum)), nil
}

// fits also calculates when there is no saved password, so that the time of
// the answer does not tell whether a user name exists.
func (h hashing) fits(ctx context.Context, keys *personal.Keys, password, saved string) (bool, error) {
	return h.fitsFor(ctx, keys, ofPassword, password, saved)
}

func (h hashing) fitsFor(ctx context.Context, keys *personal.Keys, what, password, saved string) (bool, error) {
	salt, want := make([]byte, saltLength), []byte(nil)
	if saved != "" {
		parts := strings.Split(saved, "$")
		if len(parts) != 3 || parts[0] != "1" {
			return false, errors.New("access: a saved password has an unknown form")
		}
		var err1, err2 error
		salt, err1 = base64.RawStdEncoding.DecodeString(parts[1])
		want, err2 = base64.RawStdEncoding.DecodeString(parts[2])
		if err := errors.Join(err1, err2); err != nil {
			return false, err
		}
	}
	got, err := h.slow(ctx, keys, what, password, salt)
	return err == nil && len(want) == hashLength && subtle.ConstantTimeCompare(got, want) == 1, err
}

// The 10,000 most common passwords, from the list SecLists (MIT licence).
//
//go:embed common.txt
var commonText string

var common = sync.OnceValue(func() map[string]bool {
	known := map[string]bool{}
	for line := range strings.Lines(commonText) {
		known[strings.TrimSpace(line)] = true
	}
	return known
})

var likeLetters = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// isCommon sees through the usual tricks: "P@ssw0rd2026!" is "password".
func isCommon(password string) bool {
	low := strings.ToLower(password)
	core := strings.TrimFunc(low, func(r rune) bool { return !unicode.IsLetter(r) })
	plain := likeLetters.Replace(strings.TrimRight(low, "0123456789!?.#*-_ "))
	for _, t := range []string{low, core, plain, likeLetters.Replace(low)} {
		if common()[t] {
			return true
		}
	}
	// One or two signs again and again.
	signs := map[rune]bool{}
	for _, r := range low {
		signs[r] = true
	}
	return len(signs) < 5
}

// checkPassword says what is missing. names are the words that others know:
// the user name, the person and the institution.
func checkPassword(rules coreapi.PasswordRules, password string, names ...string) error {
	wrong := func(code, message string) error { return httpapi.Wrong("password", code, message) }
	number, symbol := false, false
	for _, r := range password {
		number = number || unicode.IsDigit(r)
		symbol = symbol || !unicode.IsDigit(r) && !unicode.IsLetter(r)
	}
	switch {
	case !utf8.ValidString(password) || strings.ContainsFunc(password, unicode.IsControl):
		return wrong("field_wrong", "this text has signs that cannot be read")
	case utf8.RuneCountInString(password) < rules.Shortest:
		return wrong("password_short", fmt.Sprintf("at least %d signs", rules.Shortest))
	case rules.Number && !number:
		return wrong("password_number", "it needs a digit")
	case rules.Symbol && !symbol:
		return wrong("password_symbol", "it needs a sign that is no letter and no digit")
	case isCommon(password):
		return wrong("password_common", "many people use this password")
	}
	for _, n := range names {
		for _, w := range strings.FieldsFunc(strings.ToLower(n), func(r rune) bool { return !unicode.IsLetter(r) }) {
			if len(w) >= 4 && strings.Contains(strings.ToLower(password), w) {
				return wrong("password_name", "it holds a name that others know")
			}
		}
	}
	return nil
}

// Slow gives the slow form of a secret of somebody who is no user, such as the
// PIN of a client. What it is for goes in, so that one never fits as another.
func (m *Module) Slow(ctx context.Context, keys *personal.Keys, what, secret string) (string, error) {
	return m.hashing.makeFor(ctx, keys, what, secret)
}

// Fits compares a secret with its slow form. It takes as long without one.
func (m *Module) Fits(ctx context.Context, keys *personal.Keys, what, secret, saved string) (bool, error) {
	return m.hashing.fitsFor(ctx, keys, what, secret, saved)
}

// PasswordOfClient checks the password that a client chooses.
func PasswordOfClient(password string, names ...string) error {
	return checkPassword(coreapi.PasswordRules{Shortest: 8}, password, names...)
}
