package aliases

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

const place = "aliases.alias"

// qrBegins shows that a text is a code of ours.
const qrBegins = "BQ"

var merchant = regexp.MustCompile(`^[0-9]{6,12}$`)

// known is an alias in the form in which it is kept.
type known struct {
	kind  coreapi.AliasKind
	value string
}

func (v known) search(k *personal.Keys) []byte {
	return k.SearchValue(place, string(v.kind)+"\n"+v.value)
}

func (v known) sealed() bool {
	return v.kind == coreapi.AliasPhone || v.kind == coreapi.AliasEmail || v.kind == coreapi.AliasNationalId
}

// shown says only a little of what is personal.
func (v known) shown() string {
	switch v.kind {
	case coreapi.AliasEmail:
		at := strings.LastIndexByte(v.value, '@')
		return string([]rune(v.value)[:1]) + "•••" + v.value[at:]
	case coreapi.AliasPhone, coreapi.AliasNationalId:
		return personal.Hide(v.value, 4)
	}
	return v.value
}

// plainName leaves only what makes two names different.
func plainName(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

func plainID(text string) string { return strings.ToUpper(plainName(text)) }

func wrong(code, message string) error { return httpapi.Wrong("value", code, message) }

// nameOf reads a chosen name. Only a to z, so that no letter of another writing
// looks like one of these.
func nameOf(r coreapi.AliasRule, text string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(text))
	if len([]rune(name)) < r.Shortest || len([]rune(name)) > r.Longest {
		return "", wrong("alias_length", "a name has "+strconv.Itoa(r.Shortest)+" to "+strconv.Itoa(r.Longest)+" signs")
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' && r.Dot) {
			if r.Dot {
				return "", wrong("alias_signs", "only the letters a to z, digits and points")
			}
			return "", wrong("alias_signs", "only the letters a to z and digits")
		}
	}
	if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || strings.Contains(name, "..") {
		return "", wrong("alias_signs", "a point stands alone between two other signs")
	}
	if r.LetterFirst && (name[0] < 'a' || name[0] > 'z') {
		return "", wrong("alias_signs", "a name begins with a letter")
	}
	if !strings.ContainsFunc(name, unicode.IsLetter) { // it would look like a phone or an account
		return "", wrong("alias_signs", "a name needs a letter")
	}
	plain := plainName(name)
	for _, w := range r.Forbidden {
		if strings.Contains(plain, w) {
			return "", wrong("alias_forbidden", "the word "+w+" cannot be in a name")
		}
	}
	return name, nil
}

func emailOf(text string) (string, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	a, err := mail.ParseAddress(text)
	return text, err == nil && a.Address == text && strings.Contains(text[strings.LastIndexByte(text, '@')+1:], ".")
}

// reads brings a new alias in order, and refuses one that this client cannot
// have.
func reads(ctx context.Context, q database.Querier, k *personal.Keys, r coreapi.AliasRule, kind coreapi.AliasKind, text string, client uuid.UUID, who clients.Short, today day.Date) (v known, err error) {
	v = known{kind: kind, value: strings.TrimSpace(text)}
	if v.value == "" && kind != coreapi.AliasQr {
		return v, wrong("field_missing", "this field is empty")
	}
	switch kind {
	case coreapi.AliasName:
		v.value, err = nameOf(r, text)
	case coreapi.AliasPhone:
		rules, wrongly := phones(ctx, q, who.Office)
		if wrongly != nil {
			return v, wrongly
		}
		number, fits := organisation.PhoneIn(rules, v.value)
		if v.value = number; !fits {
			err = wrong("phone_form", "this is not a phone number")
		}
	case coreapi.AliasEmail:
		email, fits := emailOf(text)
		if v.value = email; !fits {
			err = wrong("email_form", "this is not an email address")
		}
	case coreapi.AliasNationalId:
		v.value = plainID(text)
		own, wrongly := clients.OwnsIdentity(ctx, q, k, client, v.value, today)
		if err = wrongly; err == nil && !own {
			err = wrong("alias_not_own_id", "no valid ID of this client has this number")
		}
	case coreapi.AliasMerchant:
		if v.value = plainName(text); !merchant.MatchString(v.value) {
			err = wrong("alias_signs", "a merchant number has 6 to 12 digits")
		} else if who.Kind != coreapi.ClientCompanyKind {
			err = httpapi.Wrong("kind", "alias_company", "only a company can have a merchant number")
		}
	case coreapi.AliasQr:
		b := make([]byte, 15)
		_, _ = rand.Read(b)
		v.value = qrBegins + base32.StdEncoding.EncodeToString(b)
	}
	return v, err
}

func phones(ctx context.Context, q database.Querier, office uuid.UUID) (coreapi.CountryRules, error) {
	code := ""
	if office != uuid.Nil {
		codes, err := organisation.CountryCodes(ctx, q, []uuid.UUID{office})
		if err != nil {
			return coreapi.CountryRules{}, err
		}
		code = codes[office]
	}
	if code == "" {
		var err error
		if code, err = organisation.Home(ctx, q); err != nil {
			return coreapi.CountryRules{}, err
		}
	}
	c, err := organisation.CountryOf(ctx, q, code)
	return c.Rules, err
}

// guesses are the aliases that somebody can mean with a text.
func guesses(ctx context.Context, q database.Querier, text string) (out []known, err error) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, qrBegins) && len(text) == len(qrBegins)+24 {
		return []known{{coreapi.AliasQr, text}}, nil
	}
	if email, fits := emailOf(text); fits {
		return []known{{coreapi.AliasEmail, email}}, nil
	}
	rules, err := phones(ctx, q, uuid.Nil)
	if err != nil {
		return nil, err
	}
	if number, fits := organisation.PhoneIn(rules, text); fits {
		out = append(out, known{coreapi.AliasPhone, number})
	}
	out = append(out, known{coreapi.AliasName, strings.ToLower(text)})
	if digits := plainName(text); merchant.MatchString(digits) {
		out = append(out, known{coreapi.AliasMerchant, digits})
	}
	return append(out, known{coreapi.AliasNationalId, plainID(text)}), nil
}

// partly is a name as a sender sees it. The name of a company is no secret.
func partly(name string, kind coreapi.ClientKind, shown coreapi.AliasRuleShown) string {
	if kind == coreapi.ClientCompanyKind {
		return name
	}
	words := strings.Fields(name)
	for n, w := range words {
		if n > 0 || shown == coreapi.ShowFirstLetters {
			words[n] = string([]rune(w)[:1]) + "•••"
		}
	}
	return strings.Join(words, " ")
}
