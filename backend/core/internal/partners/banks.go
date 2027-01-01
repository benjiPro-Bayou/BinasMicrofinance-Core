package partners

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

func banks(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.Bank, error) {
	rows, err := q.Query(ctx, `SELECT b.id, b.version, b.name, b.short_name, b.kind, b.code, b.country, b.number_least, b.number_most, b.number_signs, b.check_digit, b.alias, b.active, p.id, p.name
		FROM partners.bank b LEFT JOIN partners.partner p ON p.id = b.partner_id WHERE `+where+` ORDER BY b.kind, lower(b.name)`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (b coreapi.Bank, err error) {
		var partner *uuid.UUID
		var name *string
		err = r.Scan(&b.Id, &b.Version, &b.Name, &b.ShortName, &b.Kind, &b.Code, &b.Country, &b.NumberLeast, &b.NumberMost, &b.NumberSigns, &b.CheckDigit, &b.Alias, &b.Active, &partner, &name)
		if partner != nil {
			b.Partner = &coreapi.Named{Id: *partner, Name: *name}
		}
		return b, err
	})
}

func Banks(ctx context.Context, q database.Querier) ([]coreapi.Bank, error) {
	return banks(ctx, q, `true`)
}

func SaveBank(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.BankInput) (int, error) {
	if err := errors.Join(record.NewID(id, in.Version), record.Texts(map[string]*string{"name": &in.Name, "short_name": &in.ShortName})); err != nil {
		return 0, err
	}
	if in.NumberMost < in.NumberLeast {
		return 0, wrong("number_most", "the longest number is shorter than the shortest")
	}
	if in.CheckDigit == coreapi.BankCheckLuhn && in.NumberSigns != coreapi.SignsDigits {
		return 0, wrong("check_digit", "this check counts only digits")
	}
	if err := knownCountry(ctx, tx, in.Country); err != nil {
		return 0, err
	}
	if in.PartnerId != nil {
		if err := known(ctx, tx, "partner_id", *in.PartnerId); err != nil {
			return 0, err
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: BankRecord, ID: id}, in.Version, byConstraint, func() (*coreapi.Bank, error) {
		list, err := banks(ctx, tx, `b.id = $1`, id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return &list[0], nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `
			INSERT INTO partners.bank (id, name, short_name, kind, code, country, number_least, number_most, number_signs, check_digit, alias, partner_id, active, change_id, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15 + 1)`, `
			UPDATE partners.bank SET name = $2, short_name = $3, kind = $4, code = $5, country = $6, number_least = $7, number_most = $8, number_signs = $9, check_digit = $10, alias = $11, partner_id = $12, active = $13,
				change_id = $14, version = version + 1 WHERE id = $1 AND version = $15`,
			id, in.Name, in.ShortName, in.Kind, in.Code, in.Country, in.NumberLeast, in.NumberMost, in.NumberSigns, in.CheckDigit, in.Alias, in.PartnerId, in.Active, c.ID)
	})
}

// BankCoded finds a bank in use by the code that partners know.
func BankCoded(ctx context.Context, q database.Querier, code string) (b coreapi.Bank, there bool, err error) {
	if code == "" {
		return b, false, nil
	}
	list, err := banks(ctx, q, `b.code = $1 AND b.active`, code)
	if err != nil || len(list) != 1 {
		return b, false, err
	}
	return list[0], true, nil
}

func known(ctx context.Context, q database.Querier, field string, id uuid.UUID) error {
	p, err := one(ctx, q, id)
	if err == nil && p == nil {
		return httpapi.Wrong(field, "partner_unknown", "there is no such partner")
	}
	return err
}

func Choices(ctx context.Context, q database.Querier) (coreapi.PartnerChoices, error) {
	out, err := choices(ctx, q)
	if out == nil {
		out = &coreapi.PartnerChoices{Items: []coreapi.PartnerChoice{}}
	}
	return *out, err
}

func choices(ctx context.Context, q database.Querier) (*coreapi.PartnerChoices, error) {
	var out coreapi.PartnerChoices
	var content []byte
	err := q.QueryRow(ctx, `SELECT version, content FROM partners.choices`).Scan(&out.Version, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, json.Unmarshal(content, &out.Items)
}

// SaveChoices changes the whole list. The first line that fits a payment
// counts, so two lines for the same payment are refused.
func SaveChoices(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.PartnerChoices) (int, error) {
	for n, x := range in.Items {
		at := func(field string) string { return fmt.Sprintf("items.%d.%s", n, field) }
		if (x.To == coreapi.ToOne) != (x.BankId != nil) {
			return 0, wrong(at("bank_id"), "choose a bank only when the line is for one bank")
		}
		if x.BankId != nil {
			list, err := banks(ctx, tx, `b.id = $1`, *x.BankId)
			if err != nil {
				return 0, err
			}
			if len(list) == 0 {
				return 0, httpapi.Wrong(at("bank_id"), "bank_unknown", "there is no such bank or wallet")
			}
		}
		if err := known(ctx, tx, at("first"), x.First); err != nil {
			return 0, err
		}
		if x.Second != nil {
			if *x.Second == x.First {
				return 0, httpapi.Wrong(at("second"), "partner_twice", "the second partner is the same as the first")
			}
			if err := known(ctx, tx, at("second"), *x.Second); err != nil {
				return 0, err
			}
		}
		if _, _, err := between(x); err != nil {
			return 0, wrong(at("up_to"), "the amounts must be above zero, and the upper one higher")
		}
		for m, y := range in.Items[:n] {
			if x.Service == y.Service && x.To == y.To && (x.BankId == nil || *x.BankId == *y.BankId) && overlap(x, y) {
				return 0, httpapi.Wrong(at("first"), "choice_twice", fmt.Sprintf("line %d is already for these payments", m+1))
			}
		}
	}
	content, err := json.Marshal(in.Items)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: ChoiceRecord}, in.Version, byConstraint,
		func() (*coreapi.PartnerChoices, error) { return choices(ctx, tx) }, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO partners.choices (content, change_id, version) VALUES ($1, $2, $3 + 1)`,
				`UPDATE partners.choices SET content = $1, change_id = $2, version = version + 1 WHERE version = $3`, content, c.ID)
		})
}

// between gives the amounts of a line: above the first, up to the second,
// which is nothing when there is no end.
func between(x coreapi.PartnerChoice) (above decimal.Decimal, upTo *decimal.Decimal, err error) {
	if x.Above != nil {
		if above, err = money.ParseDecimal(*x.Above); err != nil || above.IsNegative() {
			return above, nil, errors.Join(money.ErrFormat, err)
		}
	}
	if x.UpTo != nil {
		end, err := money.ParseDecimal(*x.UpTo)
		if err != nil || !end.GreaterThan(above) {
			return above, nil, errors.Join(money.ErrFormat, err)
		}
		upTo = &end
	}
	return above, upTo, nil
}

func overlap(x, y coreapi.PartnerChoice) bool {
	xAbove, xUp, _ := between(x)
	yAbove, yUp, _ := between(y)
	return (xUp == nil || yAbove.LessThan(*xUp)) && (yUp == nil || xAbove.LessThan(*yUp))
}

// Route gives the partners for a payment, the first choice first. A bank that
// only one partner reaches has no other.
func Route(ctx context.Context, q database.Querier, service coreapi.PartnerServiceName, b coreapi.Bank, amount decimal.Decimal) ([]uuid.UUID, error) {
	if b.Partner != nil {
		return []uuid.UUID{b.Partner.Id}, nil
	}
	all, err := Choices(ctx, q)
	if err != nil {
		return nil, err
	}
	group := coreapi.ToBanks
	if b.Kind == coreapi.BankKindKindWallet {
		group = coreapi.ToWallets
	}
	// A line for this one bank comes before one for all of them.
	for _, to := range []coreapi.PartnerChoiceTo{coreapi.ToOne, group} {
		for _, x := range all.Items {
			above, upTo, err := between(x)
			if err != nil {
				return nil, err
			}
			if string(x.Service) != string(service) || x.To != to || to == coreapi.ToOne && *x.BankId != b.Id || !amount.GreaterThan(above) || upTo != nil && amount.GreaterThan(*upTo) {
				continue
			}
			if x.Second != nil {
				return []uuid.UUID{x.First, *x.Second}, nil
			}
			return []uuid.UUID{x.First}, nil
		}
	}
	return nil, problem("no_partner", "no partner is chosen for payments to "+b.Name)
}

// Number brings the number of an account or wallet in order, and refuses one
// that this bank cannot have.
func Number(b coreapi.Bank, text string) (string, error) {
	number := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "/", "", "+", "").Replace(text))
	bad := httpapi.Wrong("number", "number_form", b.Name+" has no account with such a number")
	if n := len(number); n < b.NumberLeast || n > b.NumberMost {
		return "", bad
	}
	for _, r := range number {
		if r >= '0' && r <= '9' || b.NumberSigns == coreapi.SignsBoth && r >= 'A' && r <= 'Z' {
			continue
		}
		return "", bad
	}
	switch b.CheckDigit {
	case coreapi.BankCheckLuhn:
		sum := 0
		for n := range len(number) {
			d := int(number[len(number)-1-n] - '0')
			if n%2 == 1 {
				if d *= 2; d > 9 {
					d -= 9
				}
			}
			sum += d
		}
		if sum%10 != 0 {
			return "", bad
		}
	case coreapi.BankCheckMod97: // as in an IBAN without the turn: letters count from 10
		rest := 0
		for _, r := range number {
			if r >= 'A' {
				rest = (rest*100 + int(r-'A') + 10) % 97
			} else {
				rest = (rest*10 + int(r-'0')) % 97
			}
		}
		if rest != 1 {
			return "", bad
		}
	}
	return number, nil
}
