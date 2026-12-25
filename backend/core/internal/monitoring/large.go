package monitoring

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/sheet"
)

// otherCash adds up cash that goes through no account: loans that are paid at
// the counter, and money sent by name.
func otherCash(ctx context.Context, tx pgx.Tx, all map[clientDay]*sums, after, until uuid.UUID) error {
	list, err := cash.SeenAfter(ctx, tx, after, until, slices.Concat(counter.LoanCash, remittances.CashSources)...)
	if err != nil || len(list) == 0 {
		return err
	}
	ids := make([]uuid.UUID, len(list))
	came := map[uuid.UUID]decimal.Decimal{} // money sent and given back again is nothing
	for n, s := range list {
		ids[n] = s.About
		came[s.About] = came[s.About].Add(s.Amount)
	}
	add := func(client uuid.UUID, currency string, on day.Date, amount decimal.Decimal) {
		k := clientDay{client, currency, on}
		if all[k] == nil {
			all[k] = &sums{}
		}
		all[k].cashIn = all[k].cashIn.Add(amount)
	}
	loans, err := counter.LoansPaid(ctx, tx, ids)
	if err != nil {
		return err
	}
	for _, p := range loans {
		add(p.Client, p.Currency, p.Day, p.Amount)
	}
	sent, err := remittances.SentOf(ctx, tx, ids)
	for _, s := range sent {
		add(s.Client, s.Currency, s.Day, came[s.ID])
	}
	return err
}

// large writes down the days on which a client paid or got as much cash as the
// authority wants to know. Cash in and cash out count each by itself. What was
// told already comes back when the sums change.
func (m *Module) large(ctx context.Context, tx pgx.Tx, today day.Date, r rule, currency string, days []clientDay) error {
	var who []uuid.UUID
	var on []day.Date
	first := today.Add(-fresh)
	for _, d := range days {
		if d.currency == currency && !d.day.Before(first) {
			who, on = append(who, d.client), append(on, d.day)
		}
	}
	if len(who) == 0 {
		return nil
	}
	type hit struct {
		client  uuid.UUID
		day     day.Date
		in, out decimal.Decimal
		id      *uuid.UUID
		state   *coreapi.LargeCashState
		filed   bool
	}
	rows, err := tx.Query(ctx, `
		SELECT d.client_id, d.on_day, d.cash_in, d.cash_out, l.id, l.state, EXISTS (SELECT FROM monitoring.large_file f WHERE f.large_id = l.id)
		FROM unnest($1::uuid[], $2::date[]) t (client, day) JOIN monitoring.day d ON d.client_id = t.client AND d.on_day = t.day AND d.currency = $3
			LEFT JOIN monitoring.large l ON l.client_id = d.client_id AND l.currency = d.currency AND l.on_day = d.on_day
		WHERE l.id IS NULL AND $4 AND (d.cash_in >= $5::numeric OR d.cash_out >= $5::numeric) OR l.cash_in <> d.cash_in OR l.cash_out <> d.cash_out`, who, on, currency, r.active, r.amount)
	if err != nil {
		return err
	}
	hits, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (h hit, err error) {
		return h, r.Scan(&h.client, &h.day, &h.in, &h.out, &h.id, &h.state, &h.filed)
	})
	if err != nil || len(hits) == 0 {
		return err
	}
	c, err := change.OnServer(ctx, tx, "monitoring.large.find", today, change.ServerWork)
	if err != nil {
		return err
	}
	settings, err := Days(ctx, tx)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(hits))
	for n, h := range hits {
		ids[n] = h.client
	}
	known, err := clients.Shorts(ctx, tx, ids)
	if err != nil {
		return err
	}
	for _, h := range hits {
		office := known[h.client].Office
		var id uuid.UUID
		var old *map[string]any
		if h.id == nil {
			due, err := organisation.After(ctx, tx, office, today, settings.Alerts)
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `INSERT INTO monitoring.large (client_id, office_id, currency, on_day, cash_in, cash_out, due_on, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
				h.client, office, currency, h.day, h.in, h.out, due, c.ID).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			id = *h.id
			if old, err = largeLine(ctx, tx, id); err != nil {
				return err
			}
			// A file that was made says something else now, so there must be a new one.
			state := coreapi.LargeOpen
			if !h.filed && h.in.LessThan(r.amount) && h.out.LessThan(r.amount) {
				state = coreapi.LargeDropped
			}
			if _, err := tx.Exec(ctx, `UPDATE monitoring.large SET cash_in = $2, cash_out = $3, state = $4, version = version + 1, change_id = $5 WHERE id = $1`, id, h.in, h.out, state, c.ID); err != nil {
				return err
			}
		}
		line, err := largeLine(ctx, tx, id)
		if err != nil {
			return err
		}
		l := audit.Line{Record: LargeRecord, ID: id, Office: office, New: line}
		if old != nil {
			l.Old = old
		}
		if err := audit.Changed(ctx, tx, c, l); err != nil {
			return err
		}
	}
	return nil
}

type largeRow struct {
	coreapi.LargeCash
	client, office uuid.UUID
	in, out        decimal.Decimal
}

func larges(ctx context.Context, q database.Querier, rest string, args ...any) ([]largeRow, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT x.id, x.client_id, x.office_id, x.currency, x.on_day, x.cash_in, x.cash_out, x.due_on, x.state, x.version FROM monitoring.large x `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l largeRow, err error) {
		return l, r.Scan(&l.Id, &l.client, &l.office, &l.Currency, &l.Day, &l.in, &l.out, &l.DueOn, &l.State, &l.Version)
	})
	if err != nil {
		return nil, err
	}
	var who, offices []uuid.UUID
	for _, l := range list {
		who, offices = append(who, l.client), append(offices, l.office)
	}
	names, places, _, err := namesOf(ctx, q, who, offices, nil)
	if err != nil {
		return nil, err
	}
	write, err := amounts(ctx, q)
	for n := range list {
		l := &list[n]
		l.Client, l.Office = named(names, l.client), named(places, l.office)
		l.CashIn, l.CashOut = write(l.Currency, l.in), write(l.Currency, l.out)
		l.Late = l.waits() && l.DueOn.Before(today)
	}
	return list, err
}

func (l largeRow) waits() bool { return l.State == coreapi.LargeOpen || l.State == coreapi.LargeReady }

func largeLine(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	list, err := larges(ctx, q, `WHERE x.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	l := list[0]
	values := map[string]any{"name": l.Client.Name + ", " + l.Day.Words(), "client": l.client, "cash in": l.Currency + " " + l.CashIn, "cash out": l.Currency + " " + l.CashOut, "due_on": l.DueOn, "state": l.State}
	var file int
	var origin, purpose string
	var person, receipt *string
	var sent *day.Date
	err = q.QueryRow(ctx, `SELECT number, origin, purpose, person, sent_on, receipt FROM monitoring.large_file WHERE large_id = $1 ORDER BY number DESC LIMIT 1`, id).Scan(&file, &origin, &purpose, &person, &sent, &receipt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &values, nil
	}
	values["file"], values["where the money comes from"], values["purpose"] = file, origin, purpose
	if person != nil {
		values["who came"] = *person
	}
	if receipt != nil {
		values["receipt"], values["sent_on"] = *receipt, sent
	}
	return &values, err
}

// Larges gives the days with large cash: those that the authority does not
// know yet by their last day, the others with the newest first.
func Larges(ctx context.Context, q database.Querier, p coreapi.ListLargeCashParams) (out coreapi.LargeCashList, err error) {
	out.Items = []coreapi.LargeCash{}
	w := choose(ctx)
	order, next := ` ORDER BY x.due_on, x.id`, `(x.due_on, x.id) > (SELECT due_on, id FROM monitoring.large WHERE id = ?)`
	state := coreapi.LargeOpen
	switch value(p.List) {
	case coreapi.LargeListReady:
		state = coreapi.LargeReady
	case coreapi.LargeListSent:
		state = coreapi.LargeSent
		order, next = ` ORDER BY x.id DESC`, `x.id < ?`
	}
	w.and(`x.state = ?`, state)
	if err := w.about(ctx, q, "", p.Client, p.Office, p.Search); err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		w.and(next, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := larges(ctx, q, w.sql+order+fmt.Sprintf(` LIMIT %d`, limit+1), w.args...)
	if err != nil {
		return out, err
	}
	list, out.Next = page(list, limit, func(l largeRow) uuid.UUID { return l.Id })
	for _, l := range list {
		out.Items = append(out.Items, l.LargeCash)
	}
	return out, nil
}

func seenLarge(ctx context.Context, q database.Querier, id uuid.UUID) (largeRow, error) {
	w := choose(ctx)
	w.and(`x.id = ?`, id)
	list, err := larges(ctx, q, w.sql, w.args...)
	if err != nil {
		return largeRow{}, err
	}
	if len(list) == 0 {
		return largeRow{}, record.NotFound
	}
	return list[0], nil
}

// Large gives one day with its payments and the files that were made of it.
func (m *Module) Large(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (out coreapi.LargeCashFull, err error) {
	l, err := seenLarge(ctx, q, id)
	if err != nil {
		return out, err
	}
	out.Large, out.Missing, out.Files = l.LargeCash, []coreapi.LargeCashFullMissing{}, []coreapi.LargeFile{}
	if out.Payments, err = l.payments(ctx, q); err != nil {
		return out, err
	}
	who, err := aboutClient(ctx, q, k, l)
	if err != nil {
		return out, err
	}
	out.ClientNumber = who.number
	for what, text := range map[coreapi.LargeCashFullMissing]string{coreapi.LacksIdentity: who.papers, coreapi.LacksAddress: who.address, coreapi.LacksPhone: who.phone} {
		if text == "" {
			out.Missing = append(out.Missing, what)
		}
	}
	slices.Sort(out.Missing)
	write, err := amounts(ctx, q)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT number, origin, purpose, person, cash_in, cash_out, sent_on, receipt, change_id FROM monitoring.large_file WHERE large_id = $1 ORDER BY number DESC`, id)
	if err != nil {
		return out, err
	}
	var changes []uuid.UUID
	out.Files, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (f coreapi.LargeFile, err error) {
		var in, went decimal.Decimal
		var by uuid.UUID
		err = r.Scan(&f.Number, &f.Origin, &f.Purpose, &f.Person, &in, &went, &f.SentOn, &f.Receipt, &by)
		f.CashIn, f.CashOut = write(l.Currency, in), write(l.Currency, went)
		changes = append(changes, by)
		return f, err
	})
	if err != nil {
		return out, err
	}
	made, err := m.Made(ctx, q, changes)
	for n := range out.Files {
		x := made[changes[n]]
		out.Files[n].MadeBy = x.AskedBy
		if len(x.ApprovedBy) > 0 {
			out.Files[n].ApprovedBy = &x.ApprovedBy[len(x.ApprovedBy)-1]
		}
	}
	return out, err
}

// payments gives all cash of the client on this day, over all branches.
func (l largeRow) payments(ctx context.Context, q database.Querier) ([]coreapi.LargePayment, error) {
	const most = 500
	list := []coreapi.LargePayment{}
	write, err := amounts(ctx, q)
	if err != nil {
		return nil, err
	}
	var offices []uuid.UUID
	add := func(p coreapi.LargePayment, office uuid.UUID, amount decimal.Decimal) {
		p.In, p.Amount = amount.IsPositive(), write(l.Currency, amount.Abs())
		list, offices = append(list, p), append(offices, office)
	}
	paid, err := accounts.PaidBy(ctx, q, l.client, l.Currency, l.Day, l.Day, most)
	if err != nil {
		return nil, err
	}
	entries := make([]uuid.UUID, len(paid))
	for n, p := range paid {
		entries[n] = p.Entry
	}
	where, err := ledger.Places(ctx, q, entries)
	if err != nil {
		return nil, err
	}
	persons, err := counter.Persons(ctx, q, entries)
	if err != nil {
		return nil, err
	}
	for _, p := range paid {
		if !p.Cash {
			continue
		}
		x := coreapi.LargePayment{At: p.At, What: string(p.Kind), Receipt: value(p.Receipt), Account: &p.Account}
		if name, there := persons[p.Entry]; there {
			x.Person = &name
		}
		add(x, where[p.Entry], p.Amount)
	}
	loans, err := counter.LoansPaidBy(ctx, q, l.client, l.Currency, l.Day)
	if err != nil {
		return nil, err
	}
	for _, p := range loans {
		add(coreapi.LargePayment{At: p.At, What: "loan_payment", Receipt: p.Receipt, Person: p.Person}, p.Office, p.Amount)
	}
	sent, err := remittances.SentBy(ctx, q, l.client, l.Currency, l.Day)
	if err != nil {
		return nil, err
	}
	for _, s := range sent {
		add(coreapi.LargePayment{At: time.Unix(s.ID.Time().UnixTime()), What: "remittance", Receipt: s.Receipt}, s.Office, s.Amount.Add(s.Fee))
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	for n := range list {
		list[n].Office = places[offices[n]]
	}
	slices.SortFunc(list, func(a, b coreapi.LargePayment) int { return a.At.Compare(b.At) })
	return list, err
}

// facts of a client in the words of a file.
type facts struct {
	number, kind, born, work, phone, papers, address string
}

func aboutClient(ctx context.Context, q database.Querier, k *personal.Keys, l largeRow) (f facts, err error) {
	c, err := clients.Get(ctx, q, k, l.Day, l.client)
	if err != nil {
		return f, err
	}
	numbers, _, _, err := clients.Numbers(ctx, q, k, l.client)
	if err != nil {
		return f, err
	}
	f = facts{number: c.Client.Number, kind: string(c.Client.Kind), phone: value(numbers.Mobile)}
	if p := c.Details.Person; p != nil {
		f.born, f.work = p.BornOn.String(), value(p.Profession)
	}
	if p := c.Details.Company; p != nil {
		f.work = value(p.BusinessLine)
	}
	if w := c.Details.Work; w != nil {
		f.work = cmp.Or(value(w.Business), f.work)
	}
	known := map[uuid.UUID]string{}
	for _, p := range numbers.Papers {
		known[p.Id] = p.Number
	}
	var papers []string
	for _, p := range c.Papers {
		if number := known[p.Id]; p.Kind == coreapi.PaperIdentity && p.Status == coreapi.PaperActive && number != "" {
			papers = append(papers, strings.TrimSpace(value(p.Type)+" "+number))
		}
	}
	f.papers = strings.Join(papers, "; ")
	for _, a := range value(c.Details.Addresses) {
		if a.Current {
			f.address = strings.Join(slices.DeleteFunc(slices.Concat([]string{value(a.Street), value(a.City)}, value(a.Areas), []string{value(a.Country)}), func(t string) bool { return t == "" }), ", ")
			break
		}
	}
	return f, nil
}

// heldLarge locks a day that somebody wants to change.
func heldLarge(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (largeRow, error) {
	list, err := larges(ctx, tx, `WHERE x.id = $1 FOR UPDATE OF x`, id)
	switch {
	case err != nil:
		return largeRow{}, err
	case len(list) == 0 || reach.Check(ctx, list[0].office) != nil:
		return largeRow{}, record.NotFound
	case !list[0].waits():
		return largeRow{}, problem("large_done", "nothing has to be told about this day now")
	case list[0].Version != version:
		return largeRow{}, record.Changed
	}
	return list[0], nil
}

func (l largeRow) save(ctx context.Context, tx pgx.Tx, c change.Record, write func() error) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: LargeRecord, ID: l.Id, Office: l.office}, l.Version, nil, func() (*map[string]any, error) { return largeLine(ctx, tx, l.Id) }, write)
}

// SaveFacts writes down what the system cannot know, and makes the file for the
// authority with everything as it is now.
func SaveFacts(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.LargeFacts) (int, error) {
	if in.Person != nil && strings.TrimSpace(*in.Person) == "" {
		in.Person = nil
	}
	if err := record.Texts(map[string]*string{"origin": &in.Origin, "purpose": &in.Purpose, "person": in.Person}); err != nil {
		return 0, err
	}
	l, err := heldLarge(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	who, err := aboutClient(ctx, tx, k, l)
	if err != nil {
		return 0, err
	}
	if who.papers == "" || who.address == "" {
		return 0, problem("client_facts_missing", "the ID paper or the address of the client is missing; write it down on the page of the client first")
	}
	payments, err := l.payments(ctx, tx)
	if err != nil {
		return 0, err
	}
	var number int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(number), 0) + 1 FROM monitoring.large_file WHERE large_id = $1`, id).Scan(&number); err != nil {
		return 0, err
	}
	i, err := organisation.Institution(ctx, tx)
	if err != nil {
		return 0, err
	}
	heading := []sheet.Fact{{Name: "Report", Value: "Large cash payments"}, {Name: "Version", Value: strconv.Itoa(number)}, {Name: "Institution", Value: i.Name}, {Name: "Branch of the client", Value: l.Office.Name},
		{Name: "Day", Value: l.Day.String()}, {Name: "Client", Value: l.Client.Name}, {Name: "Client number", Value: who.number}, {Name: "Kind of client", Value: who.kind}, {Name: "Born on", Value: who.born},
		{Name: "Work or business", Value: who.work}, {Name: "ID", Value: who.papers}, {Name: "Address", Value: who.address}, {Name: "Phone", Value: who.phone}, {Name: "Currency", Value: l.Currency},
		{Name: "Cash in", Value: l.CashIn}, {Name: "Cash out", Value: l.CashOut}, {Name: "Where the money comes from", Value: in.Origin}, {Name: "Purpose", Value: in.Purpose}, {Name: "Who came instead of the client", Value: value(in.Person)}}
	table := sheet.Table{Columns: []sheet.Column{{Name: "Time", Type: "text"}, {Name: "Branch", Type: "text"}, {Name: "Direction", Type: "text"}, {Name: "Payment", Type: "text"}, {Name: "Amount", Type: "number"}, {Name: "Account", Type: "text"}, {Name: "Receipt", Type: "text"}, {Name: "Paid in by", Type: "text"}}}
	for _, p := range payments {
		way := "out"
		if p.In {
			way = "in"
		}
		at, what, account, person := p.At.UTC().Format(time.RFC3339), strings.ReplaceAll(p.What, "_", " "), value(p.Account), value(p.Person)
		table.Rows = append(table.Rows, []*string{&at, &p.Office, &way, &what, &p.Amount, &account, &p.Receipt, &person})
	}
	content, err := sheet.Write("csv", heading, table)
	if err != nil {
		return 0, err
	}
	sealed, err := k.SealFile(largePlace, id.String(), content)
	if err != nil {
		return 0, err
	}
	return l.save(ctx, tx, c, func() error {
		if _, err := tx.Exec(ctx, `INSERT INTO monitoring.large_file (large_id, number, origin, purpose, person, cash_in, cash_out, sealed, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, number, in.Origin, in.Purpose, in.Person, l.in, l.out, sealed, c.ID); err != nil {
			return err
		}
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.large SET state = 'ready', change_id = $2, version = version + 1 WHERE id = $1 AND version = $3`, id, c.ID)
	})
}

const largePlace = "monitoring.large.file"

// LargeFile gives a file as it was made, and whom it is about.
func LargeFile(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID, number int) ([]byte, audit.Line, error) {
	l, err := seenLarge(ctx, q, id)
	if err != nil {
		return nil, audit.Line{}, err
	}
	var sealed []byte
	err = q.QueryRow(ctx, `SELECT sealed FROM monitoring.large_file WHERE large_id = $1 AND number = $2`, id, number).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, audit.Line{}, record.NotFound
	}
	if err != nil {
		return nil, audit.Line{}, err
	}
	content, err := k.OpenFile(ctx, largePlace, id.String(), sealed)
	return content, audit.Line{Record: LargeRecord, ID: id, Office: l.office, New: map[string]any{"name": l.Client.Name + ", " + l.Day.Words(), "file": number}}, err
}

// KeepLargeReceipt says that the authority has the newest file. Somebody sent it
// outside of this program.
func KeepLargeReceipt(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CaseReceipt) (int, error) {
	if err := record.Texts(map[string]*string{"receipt": &in.Receipt}); err != nil {
		return 0, err
	}
	l, err := heldLarge(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	switch {
	case l.State != coreapi.LargeReady:
		return 0, problem("no_file", "write the facts and make the file first")
	case c.BusinessDate.Before(in.SentOn) || in.SentOn.Before(l.Day):
		return 0, httpapi.Wrong("sent_on", "date_wrong", "this is a day since the payments, and not after today")
	}
	return l.save(ctx, tx, c, func() error {
		if _, err := tx.Exec(ctx, `UPDATE monitoring.large_file SET sent_on = $2, receipt = $3, sent_by = $4 WHERE large_id = $1 AND number = (SELECT max(number) FROM monitoring.large_file WHERE large_id = $1)`,
			id, in.SentOn, in.Receipt, c.ID); err != nil {
			return err
		}
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.large SET state = 'sent', change_id = $2, version = version + 1 WHERE id = $1 AND version = $3`, id, c.ID)
	})
}
