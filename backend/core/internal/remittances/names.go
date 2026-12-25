package remittances

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

const referenceDigits = 12

// newReference gives twelve digits by chance, in groups of four. The receiver
// has to know it, so it must not be possible to guess the next one.
func newReference() (string, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Exp(big.NewInt(10), big.NewInt(referenceDigits), nil))
	return fmt.Sprintf("%0*d", referenceDigits, n), err
}

func grouped(reference string) string {
	var parts []string
	for part := range slices.Chunk([]byte(reference), 4) {
		parts = append(parts, string(part))
	}
	return strings.Join(parts, " ")
}

// plain leaves out what people write between the signs of a number.
func plain(number string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, number)
}

// sameName: every word of the shorter name is in the longer one, and there are
// at least two. A sender often leaves out the name of the grandfather.
func sameName(a, b string) bool {
	x, y := keys(a), keys(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	for _, word := range x {
		n := slices.Index(y, word)
		if n < 0 {
			return false
		}
		y = slices.Delete(y, n, n+1)
	}
	return len(x) >= 2
}

func keys(name string) []string {
	var out []string
	for _, word := range strings.Fields(name) {
		if key := clients.NameKey(word); key != "" {
			out = append(out, key)
		}
	}
	return out
}

// hint shows a name to somebody who has only the reference: enough to ask for
// the right ID paper, too little to tell the person what to say.
func hint(name string) string {
	words := strings.Fields(name)
	for n, w := range words {
		letters := []rune(w)
		words[n] = string(letters[0]) + strings.Repeat("•", len(letters)-1)
	}
	return strings.Join(words, " ")
}

type receiver struct {
	name  string
	phone personal.Text
	paper []byte // the value that finds the number of the ID paper
}

func readReceiver(ctx context.Context, q database.Querier, k *personal.Keys, in coreapi.RemittanceReceiver) (r receiver, err error) {
	if err := record.Texts(map[string]*string{"receiver.name": &in.Name}); err != nil {
		return r, err
	}
	r.name = strings.Join(strings.Fields(in.Name), " ")
	if len(keys(r.name)) < 2 {
		return r, httpapi.Wrong("receiver.name", "name_short", "write at least two names, as on the ID paper")
	}
	if in.Phone != nil && strings.TrimSpace(*in.Phone) != "" {
		number, ok, err := organisation.Phone(ctx, q, *in.Phone)
		if err != nil {
			return r, err
		}
		if !ok {
			return r, httpapi.Wrong("receiver.phone", "phone_form", "this is not a complete phone number")
		}
		r.phone = personal.New(number)
	}
	if in.IdNumber != nil && plain(*in.IdNumber) != "" {
		r.paper = k.SearchValue(paperPlace, plain(*in.IdNumber))
	}
	return r, nil
}

func (r receiver) sealPhone(k *personal.Keys, id uuid.UUID) ([]byte, error) {
	if r.phone.IsEmpty() {
		return nil, nil
	}
	return k.Seal(phonePlace, id.String(), r.phone)
}
