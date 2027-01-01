// Package wallets knows where the money of all mobile wallets lies. A wallet is
// a savings account that belongs to the phone number of its client. All of
// them together must be equal to the money that is held for them, each day.
package wallets

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls where the money lies.
const Record = "wallets.cover"

// Opens is how the audit trail calls a wallet that a client opens alone.
const Opens action.Name = "wallets.own.open"

func Actions() []action.Definition {
	needs := []action.Name{"wallets.cover.view", "ledger.account.view"}
	return []action.Definition{
		{Name: "wallets.cover.view", Kind: action.View, Text: "See what is in all mobile wallets, and the money that is held for them"},
		{Name: "wallets.cover.save", Kind: action.Change, Text: "Say on which account the money for the wallets lies", Needs: needs},
		{Name: "wallets.cover.move", Kind: action.Money, Text: "Book money to the account of the wallets, or back from it", Needs: needs},
		{Name: Opens, Kind: action.Guest, Text: "A client opens a mobile wallet"},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errNone  = problem("wallets_none", "there is no wallet in this currency yet")
	errCover = problem("wallets_no_cover", "say first on which account the money for the wallets lies")
)

// ID gives the key of a currency in the audit trail and among the requests.
func ID(currency string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(Record+"."+currency))
}

type cover struct {
	Version   int       `json:"version"`
	Held      uuid.UUID `json:"held"`
	Own       uuid.UUID `json:"own"`
	Automatic bool      `json:"automatic"`
}

func read(ctx context.Context, q database.Querier, currency, lock string) (*cover, error) {
	var c cover
	err := q.QueryRow(ctx, `SELECT version, held_id, own_id, automatic FROM wallets.cover WHERE currency = $1 `+lock, currency).Scan(&c.Version, &c.Held, &c.Own, &c.Automatic)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

// sums is one currency as the books have it now.
type sums struct {
	wallets     int64
	total, held decimal.Decimal
	cover       *cover
}

func (s sums) missing() decimal.Decimal { return s.total.Sub(s.held) }

// all adds up an account over all offices. Above zero is a credit.
func all(ctx context.Context, q database.Querier, accounts []uuid.UUID, currency string) (sum decimal.Decimal, err error) {
	for _, id := range accounts {
		each, err := ledger.HoldsEach(ctx, q, id)
		if err != nil {
			return sum, err
		}
		for place, d := range each {
			if place.Currency == currency {
				sum = sum.Add(d)
			}
		}
	}
	return sum, nil
}

func count(ctx context.Context, q database.Querier, currency string, b products.WalletBooks, lock string) (s sums, err error) {
	if s.cover, err = read(ctx, q, currency, lock); err != nil {
		return s, err
	}
	if s.wallets, err = accounts.CountOf(ctx, q, b.Products); err != nil {
		return s, err
	}
	if s.total, err = all(ctx, q, b.Controls, currency); err != nil || s.cover == nil {
		return s, err
	}
	s.held, err = all(ctx, q, []uuid.UUID{s.cover.Held}, currency)
	s.held = s.held.Neg()
	return s, err
}

func order(all map[string]products.WalletBooks) (out []string) {
	for currency := range all {
		out = append(out, currency)
	}
	slices.Sort(out)
	return out
}

// State gives all currencies with wallets.
func State(ctx context.Context, q database.Querier) (out coreapi.WalletState, err error) {
	out.Items = []coreapi.WalletSums{}
	books, err := products.Wallets(ctx, q)
	if err != nil {
		return out, err
	}
	for _, code := range order(books) {
		b := books[code]
		s, err := count(ctx, q, code, b, "")
		if err != nil {
			return out, err
		}
		currency, err := organisation.Currency(ctx, q, code)
		if err != nil {
			return out, err
		}
		places := int32(currency.Decimals())
		names, err := products.Names(ctx, q, b.Products)
		if err != nil {
			return out, err
		}
		x := coreapi.WalletSums{Currency: code, Products: []coreapi.Named{}, Wallets: s.wallets, Total: s.total.StringFixed(places), Mixed: append([]string{}, b.Mixed...)}
		for _, id := range b.Products {
			x.Products = append(x.Products, coreapi.Named{Id: id, Name: names[id]})
		}
		if c := s.cover; c != nil {
			known, err := ledger.Names(ctx, q, []uuid.UUID{c.Held, c.Own})
			if err != nil {
				return out, err
			}
			x.Cover = &coreapi.WalletCover{Version: c.Version, Held: coreapi.Named{Id: c.Held, Name: known[c.Held]}, Own: coreapi.Named{Id: c.Own, Name: known[c.Own]}, Automatic: c.Automatic}
			held, missing := s.held.StringFixed(places), s.missing().StringFixed(places)
			x.Held, x.Missing = &held, &missing
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// Days gives the last days of a currency.
func Days(ctx context.Context, q database.Querier, code string) (out coreapi.WalletDayList, err error) {
	out.Items = []coreapi.WalletDay{}
	currency, err := organisation.Currency(ctx, q, code)
	if errors.Is(err, record.NotFound) {
		return out, httpapi.Wrong("currency", "currency_unknown", "there is no such currency")
	}
	if err != nil {
		return out, err
	}
	places := int32(currency.Decimals())
	rows, err := q.Query(ctx, `SELECT day, wallets, total, held, moved FROM wallets.day WHERE currency = $1 ORDER BY day DESC LIMIT 100`, code)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.WalletDay, err error) {
		var total decimal.Decimal
		var held, moved *decimal.Decimal
		err = r.Scan(&x.Day, &x.Wallets, &total, &held, &moved)
		text := func(d decimal.Decimal) *string { t := d.StringFixed(places); return &t }
		x.Total = *text(total)
		if held != nil {
			x.Held, x.Missing = text(*held), text(total.Sub(*held))
		}
		if moved != nil {
			x.Moved = text(*moved)
		}
		return x, err
	})
	return out, err
}

// SaveCover says on which account the money lies, and from where it comes.
func SaveCover(ctx context.Context, tx pgx.Tx, c change.Record, currency string, in coreapi.WalletCoverInput) (int, error) {
	books, err := products.Wallets(ctx, tx)
	if err != nil {
		return 0, err
	}
	b, there := books[currency]
	if !there {
		return 0, errNone
	}
	if len(b.Mixed) > 0 {
		return 0, problem("wallets_mixed", "the product "+b.Mixed[0]+" is no wallet and uses the same ledger account; give the wallets their own")
	}
	if in.HeldId == in.OwnId {
		return 0, httpapi.Wrong("own_id", "same_account", "choose another account")
	}
	for field, id := range map[string]uuid.UUID{"held_id": in.HeldId, "own_id": in.OwnId} {
		fits, err := ledger.Usable(ctx, tx, id, []coreapi.LedgerKind{coreapi.Asset})
		if err != nil {
			return 0, err
		}
		if !fits {
			return 0, httpapi.Wrong(field, "account_kind", "choose an active account for what the institution has")
		}
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: ID(currency), Office: top}, in.Version, map[string]error{"cover_pkey": record.Changed},
		func() (*cover, error) { return read(ctx, tx, currency, "") }, func() error {
			return record.Write(ctx, tx, in.Version, `INSERT INTO wallets.cover (currency, held_id, own_id, automatic, change_id, version) VALUES ($1, $2, $3, $4, $5, $6 + 1)`,
				`UPDATE wallets.cover SET held_id = $2, own_id = $3, automatic = $4, change_id = $5, version = version + 1 WHERE currency = $1 AND version = $6`, currency, in.HeldId, in.OwnId, in.Automatic, c.ID)
		})
}

// book moves money between the two accounts. Above zero the wallets get it.
func (v cover) book(ctx context.Context, tx pgx.Tx, c change.Record, code string, sum decimal.Decimal, reference, note string) error {
	currency, err := organisation.Currency(ctx, tx, code)
	if err != nil {
		return err
	}
	amount, err := money.FromDecimal(sum.Abs(), currency)
	if err != nil {
		return err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	to, from := v.Held, v.Own
	if sum.IsNegative() {
		to, from = from, to
	}
	_, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: Record, SourceID: ID(code), Office: top, Reference: reference, Comment: note,
		Lines: []ledger.Line{{Office: top, Account: to, Debit: amount}, {Office: top, Account: from, Credit: amount}}})
	return err
}

// Move books what the bank moved.
func Move(ctx context.Context, tx pgx.Tx, c change.Record, code string, in coreapi.WalletMove) error {
	if err := record.Texts(map[string]*string{"reference": &in.Reference, "note": in.Note}); err != nil {
		return err
	}
	v, err := read(ctx, tx, code, "FOR UPDATE")
	if err != nil {
		return err
	}
	if v == nil {
		return errCover
	}
	currency, err := organisation.Currency(ctx, tx, code)
	if err != nil {
		return err
	}
	a, err := money.Parse(in.Amount, currency)
	if err != nil {
		return httpapi.Wrong("amount", "too_many_decimals", "this is no amount in "+code)
	}
	if !a.IsPositive() {
		return httpapi.Wrong("amount", "field_wrong", "this must be more than zero")
	}
	sum := a.Decimal()
	if in.Way == coreapi.WalletsGive {
		books, err := products.Wallets(ctx, tx)
		if err != nil {
			return err
		}
		s, err := count(ctx, tx, code, books[code], "")
		if err != nil {
			return err
		}
		if s.held.Sub(sum).LessThan(s.total) {
			return httpapi.Wrong("amount", "wallets_need_it", "the wallets need this money; "+decimal.Max(s.missing().Neg(), decimal.Zero).StringFixed(int32(currency.Decimals()))+" is too much there")
		}
		sum = sum.Neg()
	}
	if err := ledger.Moves(ctx, tx, c, code, a.Decimal()); err != nil {
		return err
	}
	note := "Money for the mobile wallets"
	if in.Note != nil && *in.Note != "" {
		note = *in.Note
	}
	if err := v.book(ctx, tx, c, code, sum, in.Reference, note); err != nil {
		return err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: ID(code), Office: top, New: map[string]any{"way": in.Way, "amount": code + " " + in.Amount, "reference": in.Reference, "note": in.Note}})
}

// EndDay writes down whether the wallets and the money that is held for them
// were the same. Where the institution wants it, the night books what is
// missing first.
func EndDay(ctx context.Context, tx pgx.Tx, c change.Record) error {
	books, err := products.Wallets(ctx, tx)
	if err != nil {
		return err
	}
	for _, code := range order(books) {
		s, err := count(ctx, tx, code, books[code], "FOR UPDATE")
		if err != nil {
			return err
		}
		var held, moved *decimal.Decimal
		if s.cover != nil {
			if d := s.missing(); s.cover.Automatic && !d.IsZero() {
				if err := s.cover.book(ctx, tx, c, code, d, "", "What the mobile wallets hold at the end of the day"); err != nil {
					return err
				}
				s.held, moved = s.total, &d
			}
			held = &s.held
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wallets.day (currency, day, wallets, total, held, moved) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, code, c.BusinessDate, s.wallets, s.total, held, moved); err != nil {
			return err
		}
	}
	return nil
}

// Names names the currencies for lists of changes.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := q.Query(ctx, `SELECT currency FROM wallets.cover`)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	var currency string
	_, err = pgx.ForEachRow(rows, []any{&currency}, func() error {
		if id := ID(currency); slices.Contains(ids, id) {
			out[id] = "Mobile wallets in " + currency
		}
		return nil
	})
	return out, err
}
