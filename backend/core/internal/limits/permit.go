package limits

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// national is what the National Bank allows from a day on.
type national struct {
	id                                               uuid.UUID
	currency                                         string
	personDay, personMonth, companyDay, companyMonth decimal.Decimal
	directive                                        string
	starts                                           day.Date
	files                                            []uuid.UUID
	change                                           uuid.UUID
}

func (n national) most(company bool) (inDay, inMonth decimal.Decimal) {
	if company {
		return n.companyDay, n.companyMonth
	}
	return n.personDay, n.personMonth
}

func nationals(ctx context.Context, q database.Querier, rest string, args ...any) ([]national, error) {
	rows, err := q.Query(ctx, `SELECT id, currency, person_day, person_month, company_day, company_month, directive, starts_on, files, change_id FROM limits.national `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n national, err error) {
		return n, r.Scan(&n.id, &n.currency, &n.personDay, &n.personMonth, &n.companyDay, &n.companyMonth, &n.directive, &n.starts, &n.files, &n.change)
	})
}

func nationalOn(ctx context.Context, q database.Querier, currency string, on day.Date) (*national, error) {
	list, err := nationals(ctx, q, `WHERE starts_on <= $1 ORDER BY starts_on DESC LIMIT 1`, on)
	if err != nil || len(list) == 0 || list[0].currency != currency {
		return nil, err
	}
	return &list[0], nil
}

// Nationals gives all of them, the newest first.
func (m *Module) Nationals(ctx context.Context, q database.Querier) (out coreapi.NationalLimitList, err error) {
	out.Items = []coreapi.NationalLimit{}
	if out.Currency, err = base(ctx, q); err != nil {
		return out, err
	}
	list, err := nationals(ctx, q, `ORDER BY starts_on DESC LIMIT 100`)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	var papers, changes []uuid.UUID
	for _, n := range list {
		papers, changes = append(papers, n.files...), append(changes, n.change)
	}
	known, err := files.Facts(ctx, q, papers)
	if err != nil {
		return out, err
	}
	who, err := m.Who(ctx, q, changes)
	if err != nil {
		return out, err
	}
	counted := false
	for _, n := range list {
		money, err := moneyIn(ctx, q, n.currency)
		if err != nil {
			return out, err
		}
		x := coreapi.NationalLimit{Id: n.id, Currency: n.currency, PersonDay: money.text(n.personDay), PersonMonth: money.text(n.personMonth), CompanyDay: money.text(n.companyDay), CompanyMonth: money.text(n.companyMonth),
			Directive: n.directive, StartsOn: n.starts, Files: papersOf(known, n.files), Made: who[n.change]}
		if !counted && !today.Before(n.starts) {
			x.Counts, counted = true, true
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

func papersOf(known map[uuid.UUID]coreapi.File, ids []uuid.UUID) []coreapi.File {
	out := []coreapi.File{}
	for _, id := range ids {
		if f, there := known[id]; there {
			out = append(out, f)
		}
	}
	return out
}

// SaveNational enters what counts from a day on.
func (m *Module) SaveNational(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.NationalLimitInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	if err := onlyTop(ctx, tx); err != nil {
		return 0, err
	}
	currency, err := base(ctx, tx)
	if err != nil {
		return 0, err
	}
	money, err := moneyIn(ctx, tx, currency)
	if err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"directive": &in.Directive}); err != nil {
		return 0, err
	}
	if in.StartsOn.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("starts_on", "date_past", "this day has passed")
	}
	fields := [4]string{"person_day", "person_month", "company_day", "company_month"}
	sums, kept := [4]decimal.Decimal{}, map[string]any{"name": in.Directive, "from": in.StartsOn, "currency": currency}
	for n, text := range [4]string{in.PersonDay, in.PersonMonth, in.CompanyDay, in.CompanyMonth} {
		d, err := money.read(fields[n], &text)
		if err != nil {
			return 0, err
		}
		if sums[n] = *d; n%2 == 1 && sums[n].LessThan(sums[n-1]) {
			return 0, httpapi.Wrong(fields[n], "order_wrong", "a month allows at least as much as a day")
		}
		kept[[4]string{"person, one day", "person, one month", "company, one day", "company, one month"}[n]] = money.text(sums[n])
	}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM limits.national WHERE starts_on = $1)`, in.StartsOn).Scan(&there); err != nil {
		return 0, err
	}
	if there {
		return 0, httpapi.Wrong("starts_on", "day_used", "from this day on there are amounts already; choose the next day")
	}
	if err := files.Attach(ctx, tx, c, "files", NationalRecord, id, in.Files); err != nil {
		return 0, err
	}
	if len(in.Files) > 0 {
		kept["files"] = in.Files
	}
	if _, err := tx.Exec(ctx, `INSERT INTO limits.national (id, currency, person_day, person_month, company_day, company_month, directive, starts_on, files, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, currency, sums[0], sums[1], sums[2], sums[3], in.Directive, in.StartsOn, in.Files, c.ID); err != nil {
		return 0, err
	}
	return 1, audit.Changed(ctx, tx, c, audit.Line{Record: NationalRecord, ID: id, New: kept})
}

// special is a client with a permit.
type special struct {
	id, client, office uuid.UUID
	reason             coreapi.SpecialReason
	number             string
	permitOn, lastOn   day.Date
	currency           string
	day, month         decimal.Decimal
	channels           []string
	files              []uuid.UUID
	note               *string
	starts             time.Time
	stoppedAt          *time.Time
	stopReason         *string
	version            int
	change             uuid.UUID
	stop               *uuid.UUID
}

func specials(ctx context.Context, q database.Querier, rest string, args ...any) ([]special, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, office_id, reason, permit_number, permit_on, last_on, currency, day, month, channels, files, note, starts_at, stopped_at, stop_reason, version, change_id, stop_id FROM limits.special `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s special, err error) {
		return s, r.Scan(&s.id, &s.client, &s.office, &s.reason, &s.number, &s.permitOn, &s.lastOn, &s.currency, &s.day, &s.month, &s.channels, &s.files, &s.note, &s.starts, &s.stoppedAt, &s.stopReason, &s.version, &s.change, &s.stop)
	})
}

// specialOf gives the special limit that counts for a payment, the newest one
// when there are two.
func specialOf(ctx context.Context, q database.Querier, w want, today day.Date) (*special, error) {
	list, err := specials(ctx, q, `WHERE client_id = $1 AND stopped_at IS NULL AND last_on >= $2 AND currency = $3 AND (channels IS NULL OR $4 = ANY(channels)) ORDER BY starts_at DESC LIMIT 1`, w.client, today, w.currency, string(w.channel))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

var specialWords = map[coreapi.SpecialReason]string{coreapi.SpecialTaxPayer: "High tax payer", coreapi.SpecialExporter: "Exporter", coreapi.SpecialPublicBody: "Public body", coreapi.SpecialOther: "Other"}

func (s special) kept(m moneys, name string) map[string]any {
	out := map[string]any{"name": name, "why": specialWords[s.reason], "permit": s.number, "date of the permit": s.permitOn, "last day": s.lastOn, "one day": m.full(s.day), "one month": m.full(s.month), "files": s.files}
	if s.channels != nil {
		out["channels"] = strings.Join(s.channels, ", ")
	}
	if s.note != nil {
		out["note"] = *s.note
	}
	return out
}

// SaveSpecial asks for a special limit. A person at head office decides.
func (m *Module) SaveSpecial(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.SpecialLimitInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	who, err := client(ctx, tx, in.ClientId)
	if err != nil {
		return 0, err
	}
	s := special{client: in.ClientId, office: who.Office, reason: in.Reason, number: in.PermitNumber, permitOn: in.PermitOn, lastOn: in.LastOn, files: in.Files, note: in.Note}
	if err := record.Texts(map[string]*string{"permit_number": &s.number}); err != nil {
		return 0, err
	}
	if err := words("note", &s.note); err != nil {
		return 0, err
	}
	if err := explained(s.reason == coreapi.SpecialOther, s.note); err != nil {
		return 0, err
	}
	switch {
	case c.BusinessDate.Before(s.permitOn):
		return 0, httpapi.Wrong("permit_on", "date_future", "the permit is not given yet")
	case s.lastOn.Before(c.BusinessDate):
		return 0, httpapi.Wrong("last_on", "date_past", "this permit is over")
	}
	if s.currency, err = base(ctx, tx); err != nil {
		return 0, err
	}
	money, err := moneyIn(ctx, tx, s.currency)
	if err != nil {
		return 0, err
	}
	for field, x := range map[string]struct {
		text string
		to   *decimal.Decimal
	}{"day": {in.Day, &s.day}, "month": {in.Month, &s.month}} {
		d, err := money.read(field, &x.text)
		if err != nil {
			return 0, err
		}
		*x.to = *d
	}
	if s.month.LessThan(s.day) {
		return 0, httpapi.Wrong("month", "order_wrong", "a month allows at least as much as a day")
	}
	if in.Channels != nil {
		for _, x := range *in.Channels {
			s.channels = append(s.channels, string(x))
		}
	}
	h, err := clients.Holders(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	if blocks, err := blocksOf(ctx, tx, who.Office, in.ClientId, h[in.ClientId], uuid.Nil); err != nil {
		return 0, err
	} else if len(blocks) > 0 {
		return 0, problem("client_blocked", "this client is blocked; wait until the block is over")
	}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM limits.special WHERE client_id = $1 AND stopped_at IS NULL AND last_on >= $2 AND permit_number = $3)`, s.client, c.BusinessDate, s.number).Scan(&there); err != nil {
		return 0, err
	}
	if there {
		return 0, httpapi.Wrong("permit_number", "permit_used", "this client has a special limit with this permit already")
	}
	if err := files.Attach(ctx, tx, c, "files", SpecialRecord, id, in.Files); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO limits.special (id, client_id, office_id, reason, permit_number, permit_on, last_on, currency, day, month, channels, files, note, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 1, $14)`,
		id, s.client, s.office, s.reason, s.number, s.permitOn, s.lastOn, s.currency, s.day, s.month, s.channels, s.files, s.note, c.ID); err != nil {
		return 0, err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: SpecialRecord, ID: id, Office: s.office, New: s.kept(money, who.Name)}); err != nil {
		return 0, err
	}
	return 1, asksTop(ctx, tx, c)
}

func heldSpecial(ctx context.Context, tx pgx.Tx, id uuid.UUID) (special, error) {
	list, err := specials(ctx, tx, `WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return special{}, err
	}
	if len(list) == 0 {
		return special{}, record.NotFound
	}
	return list[0], nil
}

// StopSpecial ends a special limit at once. A second person looks at it
// afterwards; a no brings it back.
func (m *Module) StopSpecial(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LimitEnd) (int, error) {
	if err := onlyTop(ctx, tx); err != nil {
		return 0, err
	}
	s, err := heldSpecial(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if s.version != in.Version {
		return 0, record.Changed
	}
	if s.stoppedAt != nil || s.lastOn.Before(c.BusinessDate) {
		return 0, problem("over_already", "this is over already")
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE limits.special SET stopped_at = clock_timestamp(), stop_reason = $2, stop_id = $3, version = version + 1 WHERE id = $1`, id, in.Reason, c.ID); err != nil {
		return 0, err
	}
	return s.version + 1, m.toldSpecial(ctx, tx, c, s, map[string]any{"what": "stopped", "reason": in.Reason})
}

func (m *Module) toldSpecial(ctx context.Context, tx pgx.Tx, c change.Record, s special, more map[string]any) error {
	names, err := clients.Shorts(ctx, tx, []uuid.UUID{s.client})
	if err != nil {
		return err
	}
	more["name"], more["permit"] = names[s.client].Name, s.number
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: SpecialRecord, ID: s.id, Office: s.office, New: more}); err != nil {
		return err
	}
	return asksTop(ctx, tx, c)
}

// Answered hears what the second person said to something that was done at
// once. done is the change that did it.
func (m *Module) Answered(ctx context.Context, tx pgx.Tx, c change.Record, done uuid.UUID, yes bool) error {
	if !yes {
		list, err := specials(ctx, tx, `WHERE stop_id = $1 FOR UPDATE`, done)
		if err != nil {
			return err
		}
		for _, s := range list {
			if _, err := tx.Exec(ctx, `UPDATE limits.special SET stopped_at = NULL, stop_reason = NULL, stop_id = NULL, version = version + 1 WHERE id = $1`, s.id); err != nil {
				return err
			}
			if err := m.toldSpecial(ctx, tx, c, s, map[string]any{"what": "counts again, because the stop was not confirmed"}); err != nil {
				return err
			}
		}
	}
	list, err := blocks(ctx, tx, `WHERE change_id = $1 AND urgent FOR UPDATE`, done)
	if err != nil {
		return err
	}
	for _, b := range list {
		if err := m.confirmed(ctx, tx, c, b, yes); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) showSpecials(ctx context.Context, q database.Querier, list []special) ([]coreapi.SpecialLimit, error) {
	var papers, changes, who []uuid.UUID
	for _, s := range list {
		papers, changes, who = append(papers, s.files...), append(changes, s.change), append(who, s.client)
		if s.stop != nil {
			changes = append(changes, *s.stop)
		}
	}
	known, err := files.Facts(ctx, q, papers)
	if err != nil {
		return nil, err
	}
	made, err := m.Who(ctx, q, changes)
	if err != nil {
		return nil, err
	}
	names, err := shorts(ctx, q, who)
	if err != nil {
		return nil, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.SpecialLimit, len(list))
	for n, s := range list {
		money, err := moneyIn(ctx, q, s.currency)
		if err != nil {
			return nil, err
		}
		out[n] = coreapi.SpecialLimit{Id: s.id, Version: s.version, Client: names(s.client), Reason: s.reason, PermitNumber: s.number, PermitOn: s.permitOn, LastOn: s.lastOn, Currency: s.currency, Day: money.text(s.day), Month: money.text(s.month),
			Channels: channelsOf(s.channels), Note: s.note, State: coreapi.LimitActive, StoppedAt: s.stoppedAt, StopReason: s.stopReason, StartsAt: s.starts, Files: papersOf(known, s.files), Made: made[s.change]}
		if s.stoppedAt != nil || s.lastOn.Before(today) {
			out[n].State = coreapi.LimitEnded
		}
		if s.stop != nil {
			by := made[*s.stop]
			out[n].Stopped = &by
		}
	}
	return out, nil
}

// whose adds the conditions about clients to a list.
func (a *ask) whose(ctx context.Context, q database.Querier, below, client *uuid.UUID, search *string, office string) error {
	offices := reach.List(ctx)
	if below != nil {
		chosen, err := organisation.OfficesBelow(ctx, q, *below)
		if err != nil {
			return err
		}
		offices = reach.Both(offices, chosen)
	}
	if offices != nil {
		a.and(office, offices)
	}
	if client != nil {
		a.and(`client_id = ?`, *client)
	}
	if search != nil && strings.TrimSpace(*search) != "" {
		found, err := clients.Find(ctx, q, *search)
		if err != nil {
			return err
		}
		a.and(`client_id = ANY(?)`, found)
	}
	return nil
}

func (m *Module) Specials(ctx context.Context, q database.Querier, p coreapi.ListSpecialLimitsParams) (out coreapi.SpecialLimitList, err error) {
	out.Items = []coreapi.SpecialLimit{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	a := ask{}
	if p.State != nil {
		today, err := organisation.BusinessDate(ctx, q)
		if err != nil {
			return out, err
		}
		switch *p.State {
		case coreapi.LimitActive:
			a.and(`stopped_at IS NULL AND last_on >= ?`, today)
		case coreapi.LimitEnded:
			a.and(`(stopped_at IS NOT NULL OR last_on < ?)`, today)
		default:
			return out, nil
		}
	}
	if err := a.whose(ctx, q, p.Below, p.Client, p.Search, `office_id = ANY(?)`); err != nil {
		return out, err
	}
	if after != nil {
		a.and(`id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := specials(ctx, q, a.page(limit), a.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = m.showSpecials(ctx, q, list)
	return out, err
}

// once is an exception for one client, one amount and one day.
type once struct {
	id, client, office uuid.UUID
	currency           string
	amount             decimal.Decimal
	on                 day.Date
	reason             coreapi.ExceptionReason
	note               *string
	files              []uuid.UUID
	usedAt             *time.Time
	change             uuid.UUID
}

func onces(ctx context.Context, q database.Querier, rest string, args ...any) ([]once, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, office_id, currency, amount, on_day, reason, note, files, used_at, change_id FROM limits.exception `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o once, err error) {
		return o, r.Scan(&o.id, &o.client, &o.office, &o.currency, &o.amount, &o.on, &o.reason, &o.note, &o.files, &o.usedAt, &o.change)
	})
}

func onceOf(ctx context.Context, q database.Querier, client uuid.UUID, currency string, today day.Date) (*once, error) {
	list, err := onces(ctx, q, `WHERE client_id = $1 AND currency = $2 AND on_day = $3 AND used_at IS NULL ORDER BY amount DESC LIMIT 1`, client, currency, today)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// SaveOnce asks a person at a higher office for an exception.
func (m *Module) SaveOnce(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LimitExceptionInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	who, err := client(ctx, tx, in.ClientId)
	if err != nil {
		return 0, err
	}
	if _, err := organisation.ActiveCurrency(ctx, tx, "currency", in.Currency); err != nil {
		return 0, err
	}
	money, err := moneyIn(ctx, tx, in.Currency)
	if err != nil {
		return 0, err
	}
	amount, err := money.read("amount", &in.Amount)
	if err != nil {
		return 0, err
	}
	if in.On.Before(c.BusinessDate) || c.BusinessDate.Add(30).Before(in.On) {
		return 0, httpapi.Wrong("on", "not_in_30_days", "this is today or a day in the next 30 days")
	}
	if err := words("note", &in.Note); err != nil {
		return 0, err
	}
	if err := explained(in.Reason == coreapi.ExceptionOther, in.Note); err != nil {
		return 0, err
	}
	bank, err := nationalOn(ctx, tx, in.Currency, in.On)
	if err != nil {
		return 0, err
	}
	if bank != nil {
		if most, _ := bank.most(who.Kind != coreapi.ClientPersonKind); amount.GreaterThan(most) {
			return 0, httpapi.Wrong("amount", "above_national", "the limit of the National Bank is "+money.full(most)+" in a day; more needs a special limit with a permit")
		}
	}
	if err := files.Attach(ctx, tx, c, "files", ExceptionRecord, id, in.Files); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO limits.exception (id, client_id, office_id, currency, amount, on_day, reason, note, files, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, in.ClientId, who.Office, in.Currency, amount, in.On, in.Reason, in.Note, in.Files, c.ID); err != nil {
		return 0, err
	}
	kept := map[string]any{"name": who.Name, "amount": money.full(*amount), "on": in.On, "reason": map[coreapi.ExceptionReason]string{coreapi.ExceptionHospital: "Hospital bill", coreapi.ExceptionFuneral: "Funeral", coreapi.ExceptionBusiness: "Business payment", coreapi.ExceptionOther: "Other"}[in.Reason]}
	if in.Note != nil {
		kept["note"] = *in.Note
	}
	if len(in.Files) > 0 {
		kept["files"] = in.Files
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: ExceptionRecord, ID: id, Office: who.Office, New: kept}); err != nil {
		return 0, err
	}
	return 1, asksHigher(ctx, tx, c, who.Office)
}

func (m *Module) Onces(ctx context.Context, q database.Querier, p coreapi.ListLimitExceptionsParams) (out coreapi.LimitExceptionList, err error) {
	out.Items = []coreapi.LimitException{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	a := ask{}
	if err := a.whose(ctx, q, p.Below, p.Client, p.Search, `office_id = ANY(?)`); err != nil {
		return out, err
	}
	if after != nil {
		a.and(`id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := onces(ctx, q, a.page(limit), a.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	var papers, changes, who []uuid.UUID
	for _, o := range list {
		papers, changes, who = append(papers, o.files...), append(changes, o.change), append(who, o.client)
	}
	known, err := files.Facts(ctx, q, papers)
	if err != nil {
		return out, err
	}
	made, err := m.Who(ctx, q, changes)
	if err != nil {
		return out, err
	}
	names, err := shorts(ctx, q, who)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	for _, o := range list {
		money, err := moneyIn(ctx, q, o.currency)
		if err != nil {
			return out, err
		}
		x := coreapi.LimitException{Id: o.id, Client: names(o.client), Currency: o.currency, Amount: money.text(o.amount), On: o.on, Reason: o.reason, Note: o.note, Status: coreapi.ExceptionOpen, UsedAt: o.usedAt, Files: papersOf(known, o.files), Made: made[o.change]}
		switch {
		case o.usedAt != nil:
			x.Status = coreapi.ExceptionUsed
		case o.on.Before(today):
			x.Status = coreapi.ExceptionOver
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// HasFile says whether a permit or a paper belongs to a limit, whom it is
// about, and whether the one who asks may see it.
func HasFile(ctx context.Context, q database.Querier, kind string, id, file uuid.UUID) (name string, office uuid.UUID, err error) {
	yes, err := files.Belongs(ctx, q, kind, id, file)
	if err != nil {
		return "", office, err
	}
	if !yes {
		return "", office, record.NotFound
	}
	if kind == NationalRecord {
		list, err := nationals(ctx, q, `WHERE id = $1`, id)
		if err != nil || len(list) == 0 {
			return "", office, err
		}
		return list[0].directive, office, nil
	}
	table := map[string]string{SpecialRecord: "special", ExceptionRecord: "exception"}[kind]
	var who uuid.UUID
	if err := q.QueryRow(ctx, `SELECT client_id, office_id FROM limits.`+table+` WHERE id = $1`, id).Scan(&who, &office); err != nil {
		return "", office, err
	}
	names, err := clients.Shorts(ctx, q, []uuid.UUID{who})
	if err != nil {
		return "", office, err
	}
	return names[who].Name, office, reach.Check(ctx, office)
}
