// Package limits says how much a client can take out: by the rules of the
// National Bank, of a district or a branch, of the level of the client, and
// with a permit. It also keeps the blocks that stop all clients of an office.
// Everything counts by its times, so a limit begins and ends by itself.
package limits

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// The actions that are used by name.
const (
	StartBlock  action.Name = "limits.block.start"
	StopSpecial action.Name = "limits.special.stop"
	saveLimit   action.Name = "limits.limit.save"
	askSpecial  action.Name = "limits.special.save"
	askOnce     action.Name = "limits.exception.save"
)

func Actions() []action.Definition {
	offices := []action.Name{"organisation.office.view"}
	client := []action.Name{"organisation.office.view", "clients.client.view", "limits.client.view"}
	return []action.Definition{
		{Name: "limits.limit.view", Kind: action.View, Text: "See the limits of districts and branches", Needs: offices},
		{Name: saveLimit, Kind: action.Change, Text: "Set and end limits of districts and branches", Needs: append(slices.Clone(offices), "organisation.currency.view")},
		{Name: "limits.national.view", Kind: action.View, Text: "See the limits of the National Bank"},
		{Name: "limits.national.save", Kind: action.Change, Text: "Enter the limits of the National Bank"},
		{Name: "limits.special.view", Kind: action.View, Text: "See special limits and their permits", Needs: client},
		{Name: askSpecial, Kind: action.Change, Text: "Ask for a special limit with a permit", Needs: client},
		{Name: StopSpecial, Kind: action.Change, Check: action.Afterwards, Text: "Stop a special limit at once"},
		{Name: "limits.exception.view", Kind: action.View, Text: "See exceptions from the limits", Needs: client},
		{Name: askOnce, Kind: action.Change, Text: "Ask for an exception for one client, one amount and one day", Needs: client},
		{Name: "limits.block.view", Kind: action.View, Text: "See blocks of all clients of an office", Needs: append(slices.Clone(offices), "products.product.view")},
		{Name: "limits.block.save", Kind: action.Change, Text: "Block all clients of an office, and change or end a block", Needs: offices},
		{Name: StartBlock, Kind: action.Change, Check: action.Afterwards, Text: "Block clients at once in an emergency"},
		{Name: "limits.rule.save", Kind: action.Change, Text: "Change the rules for blocks", Needs: []action.Name{"limits.block.view"}},
		{Name: "limits.stopped.view", Kind: action.View, Text: "See payments that a limit or a block stopped", Needs: offices},
		{Name: "limits.client.view", Kind: action.View, Text: "See what a client can take out now", Needs: []action.Name{"clients.client.view"}},
	}
}

// Names in the audit trail.
const (
	LimitRecord     = "limits.limit"
	NationalRecord  = "limits.national"
	SpecialRecord   = "limits.special"
	ExceptionRecord = "limits.exception"
	BlockRecord     = "limits.block"
	ruleRecord      = "limits.rule"
)

// Kinds of messages. The three texts of a block are never sent themselves: a
// block takes them over, and can change them.
const (
	blockText    = "limits.block"
	limitText    = "limits.limit"
	permitEnds   = "limits.permit_ends"
	staffLimit   = "limits.staff_limit"
	staffBlock   = "limits.staff_block"
	staffPermit  = "limits.staff_permit"
	staffReview  = "limits.staff_review"
	usualText    = "limits.text_"
	permitNotice = 14 // days before the last day of a permit
)

func Messages() []messages.Kind {
	field := func(name, text, sample string) messages.Field {
		return messages.Field{Name: name, Text: text, Sample: sample}
	}
	until, phone := field("until", "End", "26 Dec 2026, 08:00"), field("phone", "Help number", "0115 000 000")
	office, name := field("office", "Office", "Bole"), field("name", "Name of the client", "Almaz Tesfaye")
	client := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Limits and blocks", Class: inside.PaymentClass, Fields: fields, First: []string{inside.SMS}, Title: title, Body: body}
	}
	staff := func(kind, name, title, body string, fields ...messages.Field) messages.Kind {
		k := client(kind, name, title, body, fields...)
		k.Class, k.First = inside.SecurityClass, []string{inside.Email}
		return k
	}
	return []messages.Kind{
		client(blockText, "Clients are blocked", "From your branch", "[text]", field("text", "The text of the block", "You cannot take out money until 26 Dec 2026, 08:00.")),
		client(usualText+"services", "Usual text: no new services", "From your branch", "New accounts and loans are not possible until [until]. Everything else works as always. Help: [phone]", until, phone),
		client(usualText+"money", "Usual text: no money out", "From your branch", "You cannot take out money until [until]. Your money is safe. You can still repay your loan and receive money. Help: [phone]", until, phone),
		client(usualText+"access", "Usual text: no access", "From your branch", "The app is closed until [until]. Your money is safe. You can repay your loan at every branch. Help: [phone]", until, phone),
		client(limitText, "Clients hear of a limit", "New limit", "You can take out at most [amount]. Help: [phone]", field("amount", "The amounts", "ETB 25,000.00 at once and ETB 50,000.00 in a day"), phone),
		client(permitEnds, "A special limit ends soon", "Your special limit ends", "Your special limit ends on [until]. For a new one, bring a new permit of the National Bank to your branch.", field("until", "Last day", "7 Jul 2027")),
		staff(staffLimit, "A limit for the branch", "New limit for [office]", "From [from] on a limit counts for [office]: [amount]. Please look at Limits and blocks.", office, field("from", "Start", "24 Dec 2026, 08:00"), field("amount", "The amounts", "ETB 25,000.00 at once")),
		staff(staffBlock, "Clients of the branch are blocked", "Clients of [office] are blocked", "Clients of [office] are blocked until [until]. Please look at Limits and blocks for what they can still do.", office, until),
		staff(staffPermit, "A special limit of a client ends", "A special limit ends", "The special limit of [name] ends on [until]. A new one needs a new permit.", name, field("until", "Last day", "7 Jul 2027")),
		staff(staffReview, "A limit waits for a review", "Look at a limit again", "The limit for [office] was to be looked at again on [until].", office, field("until", "Day", "2027-03-31")),
	}
}

// Module holds what the other parts of the program do for limits.
type Module struct {
	// Who tells who asked for changes and who approved them.
	Who func(ctx context.Context, q database.Querier, changes []uuid.UUID) (map[uuid.UUID]coreapi.LimitMade, error)
	// Works says whether an office works at this moment.
	Works func(ctx context.Context, q database.Querier, office uuid.UUID) (bool, error)
	// Texts gives a text of a message in all languages that have one.
	Texts func(ctx context.Context, q database.Querier, kind string) ([]coreapi.BlockText, error)
	// TellClient and TellStaff send messages. Staff are those who may do an
	// action and work at one of the offices, or anywhere when there are none.
	TellClient func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, client uuid.UUID, kind string, values func(language string) map[string]string) (bool, error)
	TellStaff  func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, may action.Name, offices []uuid.UUID, kind string, values map[string]string) error
}

func problem(code, message string) httpapi.Problem {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// words brings a free text in order; an empty one is none.
func words(field string, t **string) error {
	if *t == nil || strings.TrimSpace(**t) == "" {
		*t = nil
		return nil
	}
	text := strings.ReplaceAll(**t, "\n", " ")
	*t = &text
	return record.Texts(map[string]*string{field: *t})
}

// explained refuses the reason "other" without a note.
func explained(isOther bool, note *string) error {
	if isOther && note == nil {
		return httpapi.Wrong("note", "field_missing", "say in a note what the reason is")
	}
	return nil
}

// moneys reads amounts in one currency.
type moneys struct {
	currency string
	places   int32
}

func moneyIn(ctx context.Context, q database.Querier, currency string) (moneys, error) {
	c, err := organisation.Currency(ctx, q, currency)
	if err != nil {
		return moneys{}, err
	}
	return moneys{currency, int32(c.Decimals())}, nil
}

func (m moneys) read(field string, text *string) (*decimal.Decimal, error) {
	if text == nil {
		return nil, nil
	}
	d, err := decimal.NewFromString(*text)
	switch {
	case err != nil:
		return nil, err // the agreement has checked it
	case !d.IsPositive():
		return nil, httpapi.Wrong(field, "field_wrong", "this must be more than zero")
	case !d.Equal(d.Round(m.places)):
		return nil, httpapi.Wrong(field, "too_many_decimals", "this currency has fewer digits after the point")
	}
	return &d, nil
}

func (m moneys) text(d decimal.Decimal) string { return d.StringFixed(m.places) }

func (m moneys) full(d decimal.Decimal) string { return m.currency + " " + m.text(d) }

func (m moneys) maybe(d *decimal.Decimal) *string {
	if d == nil {
		return nil
	}
	t := m.text(*d)
	return &t
}

// base is the currency of the institution, in which the National Bank and the
// levels of clients count.
func base(ctx context.Context, q database.Querier) (string, error) {
	i, err := organisation.Institution(ctx, q)
	return i.GroupCurrency, err
}

// places checks the offices of a limit or a block, and gives their names.
func places(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	for n, id := range ids {
		if slices.Contains(ids[:n], id) {
			return nil, httpapi.Wrong("offices", "row_twice", "the same office is there twice")
		}
		if err := reach.Check(ctx, id); err != nil {
			return nil, err
		}
		if err := organisation.OpenOffice(ctx, tx, "offices", id); err != nil {
			return nil, err
		}
	}
	return organisation.OfficeNames(ctx, tx, ids)
}

func listed(names map[uuid.UUID]string, ids []uuid.UUID) string {
	out := make([]string, len(ids))
	for n, id := range ids {
		out[n] = names[id]
	}
	return strings.Join(out, ", ")
}

// around is an office and all those above it, the nearest first.
func around(ctx context.Context, q database.Querier, office uuid.UUID) ([]uuid.UUID, error) {
	if office == uuid.Nil {
		return []uuid.UUID{}, nil
	}
	above, err := organisation.OfficesAbove(ctx, q, office)
	return append([]uuid.UUID{office}, above...), err
}

// asksHigher lets a person at a higher office decide: the nearest one that is
// above all these offices. Above head office there is only head office.
func asksHigher(ctx context.Context, tx pgx.Tx, c change.Record, offices ...uuid.UUID) error {
	var common []uuid.UUID
	for n, id := range offices {
		above, err := organisation.OfficesAbove(ctx, tx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			common = above
		} else {
			common = slices.DeleteFunc(common, func(o uuid.UUID) bool { return !slices.Contains(above, o) })
		}
	}
	if len(common) > 0 {
		c.AskedOf(common[0])
		return nil
	}
	return asksTop(ctx, tx, c)
}

func asksTop(ctx context.Context, tx pgx.Tx, c change.Record) error {
	top, err := organisation.TopOffice(ctx, tx)
	if err == nil {
		c.AskedOf(top)
	}
	return err
}

// onlyTop refuses who does not work for the whole institution.
func onlyTop(ctx context.Context, q database.Querier) error {
	top, err := organisation.TopOffice(ctx, q)
	if err != nil {
		return err
	}
	if r, is := reach.Of(ctx); is && !r.Covers(top) {
		return httpapi.Problem{Status: http.StatusForbidden, Code: "head_office_only", Message: "only a person at head office can do this"}
	}
	return nil
}

// place is the office of an audit line: the one it is about, or none for
// several.
func place(offices []uuid.UUID) uuid.UUID {
	if len(offices) == 1 {
		return offices[0]
	}
	return uuid.Nil
}

// seen gives the offices whose limits somebody sees: the own ones, and those
// above, whose limits count for them too. Nothing stands for all.
func seen(ctx context.Context, q database.Querier, below *uuid.UUID) ([]uuid.UUID, error) {
	offices := reach.List(ctx)
	if below != nil {
		chosen, err := organisation.OfficesBelow(ctx, q, *below)
		if err != nil {
			return nil, err
		}
		offices = reach.Both(offices, chosen)
	}
	if offices == nil {
		return nil, nil
	}
	return organisation.WithAbove(ctx, q, offices)
}

// clock is the time of the database, for all computers the same.
func clock(ctx context.Context, q database.Querier) (now time.Time, err error) {
	return now, q.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
}

func shorts(ctx context.Context, q database.Querier, ids []uuid.UUID) (func(uuid.UUID) coreapi.AccountClientShort, error) {
	who, err := clients.Shorts(ctx, q, ids)
	return func(id uuid.UUID) coreapi.AccountClientShort {
		w := who[id]
		return coreapi.AccountClientShort{Id: id, Name: w.Name, Number: w.Number, Kind: w.Kind}
	}, err
}

// client checks a client for whom somebody asks something.
func client(ctx context.Context, q database.Querier, id uuid.UUID) (clients.Short, error) {
	found, err := clients.Shorts(ctx, q, []uuid.UUID{id})
	if err != nil {
		return clients.Short{}, err
	}
	s, there := found[id]
	switch {
	case !there || s.Kind == coreapi.ClientCenterKind:
		return s, httpapi.Wrong("client_id", "not_found", "choose a client")
	case s.Status != coreapi.ClientActive:
		return s, httpapi.Wrong("client_id", "client_not_active", "this client is not active")
	}
	return s, reach.Check(ctx, s.Office)
}

// Join makes what belongs to a client go along when two records are joined.
func (m *Module) Join(c *clients.Module, a *accounts.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		for _, sql := range []string{
			`UPDATE limits.special SET client_id = $2 WHERE client_id = $1`,
			`UPDATE limits.exception SET client_id = $2 WHERE client_id = $1`,
			`UPDATE limits.left_out SET until_at = clock_timestamp() WHERE client_id = $1 AND until_at IS NULL AND EXISTS (SELECT FROM limits.left_out o WHERE o.block_id = left_out.block_id AND o.client_id = $2 AND o.until_at IS NULL)`,
			`UPDATE limits.left_out SET client_id = $2 WHERE client_id = $1`,
		} {
			if _, err := tx.Exec(ctx, sql, from, to); err != nil {
				return err
			}
		}
		return nil
	})
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, _ change.Record, client uuid.UUID, w clients.Way) error {
		_, err := tx.Exec(ctx, `UPDATE limits.special SET office_id = $2 WHERE client_id = $1`, client, w.To)
		return err
	})
	a.Checks = append(a.Checks, m.check)
	a.Refused = func(ctx context.Context, tx pgx.Tx, why error) (bool, error) { return Keep(ctx, tx, why, nil) }
}
