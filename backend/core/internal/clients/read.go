package clients

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// show gives clients the way lists show them.
func show(ctx context.Context, q database.Querier, k *personal.Keys, list []client) ([]coreapi.Client, error) {
	var offices, staff []uuid.UUID
	for _, c := range list {
		if offices = append(offices, c.office); c.staff != nil {
			staff = append(staff, *c.staff)
		}
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	people, err := organisation.RecordNames(ctx, q, staff)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.Client, len(list))
	for n, c := range list {
		out[n] = coreapi.Client{Id: c.id, Kind: c.kind, Number: c.number, Name: c.name, Office: coreapi.Named{Id: c.office, Name: places[c.office]}, Status: c.status,
			BornOn: c.bornOn, Level: c.level, Risk: c.risk, CheckOn: c.checkOn, PaperUntil: c.paperUntil, RegisteredOn: c.registeredOn}
		if p := c.details.Person; p != nil {
			out[n].LocalName = p.LocalName
		} else if p := c.details.Company; p != nil {
			out[n].LocalName = p.LocalName
		}
		if c.staff != nil {
			out[n].Staff = &coreapi.Named{Id: *c.staff, Name: people[*c.staff]}
		}
		if c.mobile != nil {
			text, err := hidden(ctx, k, mobilePlace, c.id, c.mobile)
			if err != nil {
				return nil, err
			}
			out[n].Mobile = &text
		}
	}
	return out, nil
}

// where collects the conditions of a list. Only those in use go into the
// question, so that the database finds the best way through millions of rows.
type where struct {
	parts []string
	args  []any
}

func (w *where) arg(v any) string {
	w.args = append(w.args, v)
	return "$" + strconv.Itoa(len(w.args))
}

// and adds a condition with one value at the question mark.
func (w *where) and(sql string, v any) {
	w.parts = append(w.parts, strings.ReplaceAll(sql, "?", w.arg(v)))
}

func (w *where) offices(list []uuid.UUID) {
	if len(list) == 1 {
		w.and(`c.office_id = ?`, list[0])
	} else if list != nil {
		w.and(`c.office_id = ANY(?)`, list)
	}
}

// lookedAfterBy takes the number of a member of staff, or "nobody".
func (w *where) lookedAfterBy(staff *string) error {
	if staff == nil {
		return nil
	}
	id, err := uuid.Parse(*staff)
	switch {
	case *staff == "nobody":
		w.parts = append(w.parts, `c.staff_id IS NULL`)
	case err != nil:
		return httpapi.Wrong("staff", "field_wrong", "this is not the number of a member of staff")
	default:
		w.and(`c.staff_id = ?`, id)
	}
	return nil
}

func (w *where) text() string { return `WHERE ` + strings.Join(w.parts, ` AND `) }

// within gives the offices that the user may see, or those of them below one.
func within(ctx context.Context, q database.Querier, below *uuid.UUID) ([]uuid.UUID, error) {
	list := reach.List(ctx)
	if below == nil {
		return list, nil
	}
	chosen, err := organisation.OfficesBelow(ctx, q, *below)
	return reach.Both(list, chosen), err
}

func List(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, p coreapi.ListClientsParams) (out coreapi.ClientList, err error) {
	name, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices, err := within(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	w := where{}
	w.offices(offices)
	if p.Kind != nil {
		w.and(`c.kind = ?`, *p.Kind)
	} else {
		w.parts = append(w.parts, `c.kind IN ('person', 'company')`)
	}
	switch {
	case p.Due != nil:
		w.parts = append(w.parts, `c.status = 'active'`)
	case p.Status != nil:
		if !p.Status.Valid() {
			return out, httpapi.Wrong("status", "field_wrong", "there is no such status")
		}
		// It stands in the question itself, so that the small indexes count.
		w.parts = append(w.parts, `c.status = '`+string(*p.Status)+`'`)
	default:
		w.parts = append(w.parts, `c.status IN ('pending', 'active')`)
	}
	if err := w.lookedAfterBy(p.Staff); err != nil {
		return out, err
	}
	if p.Due != nil {
		if err := w.due(ctx, q, coreapi.ClientDue(*p.Due), today); err != nil {
			return out, err
		}
	}
	if p.Risk != nil {
		w.and(`c.risk = ?`, *p.Risk)
	}
	if p.PublicOffice != nil {
		w.and(`c.public_office = ?`, *p.PublicOffice)
	}
	if p.Search != nil {
		ids, err := exact(ctx, q, k, *p.Search)
		if err != nil {
			return out, err
		}
		if len(ids) > 0 {
			w.and(`c.id = ANY(?)`, ids)
		} else {
			w.words(*p.Search)
		}
	}
	counted := w.text()
	countArgs := slices.Clone(w.args)
	if after != nil {
		w.parts = append(w.parts, `(c.normal, c.id) > (`+w.arg(name)+`, `+w.arg(after)+`)`)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, w.text()+` ORDER BY c.normal, c.id LIMIT `+strconv.Itoa(limit+1), w.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{Sort: list[limit-1].normal, ID: list[limit-1].id}.Text()
	}
	if out.Items, err = show(ctx, q, k, list); err != nil {
		return out, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, c := range list {
		ids[n] = c.id
	}
	extra, texts, err := products.InList(ctx, q, products.OfClient, ids)
	if err != nil {
		return out, err
	}
	if len(extra) > 0 {
		out.ExtraColumns = &extra
		for n := range out.Items {
			if t := texts[out.Items[n].Id]; t != nil {
				out.Items[n].Extra = &t
			}
		}
	}
	out.Count, err = count(ctx, q, counted, countArgs)
	return out, err
}

func count(ctx context.Context, q database.Querier, chosen string, args []any) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM clients.client c `+chosen+` LIMIT `+strconv.Itoa(listing.MostCounted)+`) x`, args...).Scan(&n)
}

func (w *where) due(ctx context.Context, q database.Querier, what coreapi.ClientDue, today day.Date) error {
	switch what {
	case coreapi.ClientDueCheck:
		w.and(`c.check_on <= ?`, today)
		return nil
	case coreapi.ClientDueData:
		w.parts = append(w.parts, `c.incomplete`)
		return nil
	}
	rules, err := Rules(ctx, q)
	w.and(`c.paper_until <= ?`, today.Add(rules.PaperDays))
	return err
}

// words: each word must be in the name, in Latin or in its own letters. One or
// two letters must be the beginning of a name. The text is the one of the index
// client_words.
func (w *where) words(search string) {
	for _, word := range strings.Fields(names.Normal(search)) {
		if len([]rune(word)) < 3 {
			word = " " + word
		}
		w.and(`(' ' || c.normal || coalesce(' ' || c.local_normal, '')) LIKE ?`, "%"+word+"%")
	}
}

// Named gives clients in reach of who asks with these words in their name.
func Named(ctx context.Context, q database.Querier, text string, limit int) ([]uuid.UUID, error) {
	w := where{parts: []string{`c.status IN ('pending', 'active')`}}
	w.offices(reach.List(ctx))
	w.words(text)
	rows, err := q.Query(ctx, `SELECT c.id FROM clients.client c `+w.text()+` ORDER BY c.normal, c.id LIMIT `+strconv.Itoa(limit), w.args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// exact finds clients by a whole number: of the client, of a phone or of a
// paper. A joined record leads to the one that stays.
func exact(ctx context.Context, q database.Querier, k *personal.Keys, text string) ([]uuid.UUID, error) {
	if !strings.ContainsFunc(text, unicode.IsDigit) {
		return nil, nil
	}
	found, err := numbers.Find(ctx, q, text)
	if err != nil {
		return nil, err
	}
	ids, phones, papers := []uuid.UUID{}, [][]byte{}, [][]byte{}
	for _, f := range found {
		ids = append(ids, f.Record)
	}
	like, err := organisation.PhonesLike(ctx, q, text)
	if err != nil {
		return nil, err
	}
	for _, number := range like {
		phones = append(phones, k.SearchValue(mobilePlace, number))
	}
	countries, err := organisation.Countries(ctx, q)
	if err != nil {
		return nil, err
	}
	if len(plainNumber(text)) >= 4 {
		for _, c := range countries {
			for _, t := range c.Rules.IdTypes {
				papers = append(papers, paperSearch(k, t.Name, text))
			}
		}
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT coalesce(c.merged_into, c.id) FROM clients.client c WHERE c.id IN (
			SELECT unnest($1::uuid[]) UNION ALL SELECT id FROM clients.client WHERE mobile_search = ANY($2) UNION ALL SELECT client_id FROM clients.paper WHERE number_search = ANY($3)) LIMIT 200`, ids, phones, papers)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// The global search looks at so many names at most. Who gets more writes more
// letters.
const (
	mostLooked = 2000
	mostFound  = 20
)

// Search finds persons, companies, groups and centers of the offices that the
// user may see.
func Search(ctx context.Context, q database.Querier, k *personal.Keys, text string) (out coreapi.SearchResult, err error) {
	out.Items = []coreapi.SearchFound{}
	ids, err := exact(ctx, q, k, text)
	if err != nil {
		return out, err
	}
	w := where{}
	w.offices(reach.List(ctx))
	normal := names.Normal(text)
	switch {
	case len(ids) > 0:
		w.and(`c.id = ANY(?)`, ids)
	case !slices.ContainsFunc(strings.Fields(normal), func(word string) bool { return len([]rune(word)) >= 3 }):
		out.More = normal != ""
		return out, nil
	default:
		w.words(text)
		w.parts = append(w.parts, `c.status <> 'merged'`)
	}
	rows, err := q.Query(ctx, `SELECT c.id, c.kind, c.name, c.normal, c.number, c.office_id, c.status FROM clients.client c `+w.text()+` LIMIT `+strconv.Itoa(mostLooked), w.args...)
	if err != nil {
		return out, err
	}
	type found struct {
		coreapi.SearchFound
		weight int
		office uuid.UUID
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (f found, err error) {
		var name string
		if err = r.Scan(&f.Id, &f.Kind, &f.Name, &name, &f.Number, &f.office, &f.Status); err != nil {
			return f, err
		}
		// First the ones whose name begins that way, and those in use.
		switch {
		case strings.HasPrefix(name, normal):
		case strings.Contains(name, normal):
			f.weight = 1
		default:
			f.weight = 2
		}
		if f.Status != string(coreapi.ClientActive) && f.Status != string(coreapi.ClientPending) {
			f.weight += 3
		}
		return f, nil
	})
	if err != nil {
		return out, err
	}
	slices.SortFunc(list, func(a, b found) int {
		if a.weight != b.weight {
			return a.weight - b.weight
		}
		if n := strings.Compare(a.Name, b.Name); n != 0 {
			return n
		}
		return strings.Compare(a.Number, b.Number)
	})
	if out.More = len(list) > mostFound; out.More {
		list = list[:mostFound]
	}
	offices := make([]uuid.UUID, len(list))
	for n, f := range list {
		offices[n] = f.office
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	for _, f := range list {
		f.Office = places[f.office]
		out.Items = append(out.Items, f.SearchFound)
	}
	return out, err
}

// Summary counts the clients of the offices that the user may see.
func Summary(ctx context.Context, q database.Querier, today day.Date, below *uuid.UUID) (out coreapi.ClientSummary, err error) {
	offices, err := within(ctx, q, below)
	if err != nil {
		return out, err
	}
	if err := q.QueryRow(ctx, `
		SELECT coalesce(sum(clients) FILTER (WHERE status = 'active' AND kind IN ('person', 'company')), 0)::bigint, coalesce(sum(clients) FILTER (WHERE status = 'pending'), 0)::bigint,
			coalesce(sum(clients) FILTER (WHERE status = 'active' AND kind = 'group'), 0)::bigint, coalesce(sum(clients) FILTER (WHERE status = 'active' AND kind = 'center'), 0)::bigint
		FROM clients.total WHERE $1::uuid[] IS NULL OR office_id = ANY($1)`, offices).Scan(&out.Active, &out.Pending, &out.Groups, &out.Centers); err != nil {
		return out, err
	}
	first, err := day.Parse(today.String()[:8] + "01")
	if err != nil {
		return out, err
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM clients.client WHERE status = 'active' AND active_on >= $1 AND kind IN ('person', 'company') AND ($2::uuid[] IS NULL OR office_id = ANY($2))`, first, offices).Scan(&out.Joined); err != nil {
		return out, err
	}
	for what, to := range map[coreapi.ClientDue]*coreapi.Count{coreapi.ClientDueCheck: &out.CheckDue, coreapi.ClientDuePaper: &out.PaperDue, coreapi.ClientDueData: &out.DataDue} {
		w := where{parts: []string{`c.status = 'active'`}}
		w.offices(offices)
		if err := w.due(ctx, q, what, today); err != nil {
			return out, err
		}
		if *to, err = count(ctx, q, w.text(), w.args); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Get gives everything that the page of a client shows. Phone, email and
// paper numbers show only their end.
func Get(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, id uuid.UUID) (out coreapi.ClientFull, err error) {
	c, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if c == nil {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, c.office); err != nil {
		return out, err
	}
	short, err := show(ctx, q, k, []client{*c})
	if err != nil {
		return out, err
	}
	d := c.details
	out = coreapi.ClientFull{Client: short[0], Version: c.version, MayDecide: c.open(), Reason: c.reason, LookedOn: c.lookedOn, ActiveOn: c.activeOn, ClosedOn: c.closedOn, DiedOn: c.details.DiedOn,
		Missing: []coreapi.ClientMissing{}, NextLevel: []coreapi.ClientMissing{}, LevelUntil: c.levelUntil, Papers: []coreapi.ClientPaper{}, StaffHistory: []coreapi.ClientPeriod{},
		Details: coreapi.ClientInput{Version: c.version, OfficeId: c.office, StaffId: c.staff, Person: d.Person, Company: d.Company, Language: d.Language, Classification: d.Classification,
			ExternalId: d.ExternalID, Work: d.Work}}
	if d.Addresses != nil {
		out.Details.Addresses = &d.Addresses
	}
	if d.Family != nil {
		out.Details.Family = &d.Family
	}
	if d.Owners != nil {
		out.Details.Owners = &d.Owners
	}
	if c.publicOffice {
		out.PublicOffice = &c.publicOffice
	}
	if c.email != nil {
		text, err := hidden(ctx, k, emailPlace, id, c.email)
		if err != nil {
			return out, err
		}
		out.Email = &text
	}
	x := facts{client: c, today: today}
	if x.papers, err = papers(ctx, q, id); err != nil {
		return out, err
	}
	if c.risk != nil {
		out.RiskReasons, out.RiskByHand = ptr(ReasonsForAll(c.riskReasons)), ptr(c.riskByHand != nil)
		if x.country, err = (places{}).country(ctx, q, c.office); err != nil {
			return out, err
		}
		rules, err := Rules(ctx, q)
		if err != nil {
			return out, err
		}
		out.Missing = x.lacks(rules, c.level)
		_, out.NextLevel = x.reaches(rules)
	}
	if out.Papers, err = x.shown(ctx, q, k); err != nil {
		return out, err
	}
	if out.StaffHistory, err = periods(ctx, q, id); err != nil {
		return out, err
	}
	old, err := numbers.Old(ctx, q, id)
	if err != nil {
		return out, err
	}
	// The one of now stands there as it was written.
	old = slices.DeleteFunc(old, func(number string) bool { return numbers.Same(number, value(d.ExternalID)) })
	if len(old) > 0 {
		out.OldNumbers = &old
	}
	if c.mergedInto != nil {
		list, err := Names(ctx, q, []uuid.UUID{*c.mergedInto})
		if err != nil {
			return out, err
		}
		out.MergedInto = &coreapi.Named{Id: *c.mergedInto, Name: list[*c.mergedInto]}
	}
	rows, err := q.Query(ctx, `SELECT id, name || ', ' || number FROM clients.client WHERE merged_into = $1 ORDER BY number`, id)
	if err != nil {
		return out, err
	}
	from, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (n coreapi.Named, err error) { return n, r.Scan(&n.Id, &n.Name) })
	if len(from) > 0 {
		out.MergedFrom = &from
	}
	return out, err
}

// shown gives the papers of a client, those in use first.
func (x facts) shown(ctx context.Context, q database.Querier, k *personal.Keys) ([]coreapi.ClientPaper, error) {
	var ids []uuid.UUID
	for _, p := range x.papers {
		ids = append(ids, p.files...)
	}
	known, err := files.Facts(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := []coreapi.ClientPaper{}
	for _, p := range x.papers {
		s := coreapi.ClientPaper{Id: p.id, Version: p.version, Kind: p.kind, Type: p.typ, Country: p.country, IssuedOn: p.issuedOn, ValidUntil: p.validUntil, Note: p.note,
			Status: coreapi.PaperActive, AddedOn: p.addedOn, Files: []coreapi.File{}}
		if p.old {
			s.Status = coreapi.PaperOld
		}
		if p.number != nil {
			text, err := hidden(ctx, k, paperPlace, p.id, p.number)
			if err != nil {
				return nil, err
			}
			s.Number = &text
		}
		for _, f := range p.files {
			s.Files = append(s.Files, known[f])
		}
		out = append(out, s)
	}
	return out, nil
}

// periods tells who looked after a client and in which office, the newest
// first.
func periods(ctx context.Context, q database.Querier, id uuid.UUID) ([]coreapi.ClientPeriod, error) {
	rows, err := q.Query(ctx, `SELECT what, value_id, from_on, until_on FROM clients.period WHERE client_id = $1 ORDER BY from_on DESC, until_on DESC NULLS FIRST, what DESC, change_id DESC LIMIT 200`, id)
	if err != nil {
		return nil, err
	}
	out, ids := []coreapi.ClientPeriod{}, []uuid.UUID{}
	var p coreapi.ClientPeriod
	var who uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&p.What, &who, &p.From, &p.Until}, func() error {
		out, ids = append(out, p), append(ids, who)
		return nil
	}); err != nil {
		return nil, err
	}
	known, err := organisation.RecordNames(ctx, q, ids)
	for n := range out {
		out[n].Name = ptr(known[ids[n]])
	}
	return out, err
}

// Numbers gives phone, email and paper numbers with all digits. The caller
// notes who looked.
func Numbers(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (out coreapi.ClientNumbers, name string, office uuid.UUID, err error) {
	c, err := one(ctx, q, id)
	if err != nil {
		return out, "", office, err
	}
	if c == nil {
		return out, "", office, record.NotFound
	}
	if err := reach.Check(ctx, c.office); err != nil {
		return out, "", office, err
	}
	out.Papers = []coreapi.ClientPaperNumber{}
	plain := func(place string, id uuid.UUID, sealed []byte) (*string, error) {
		if sealed == nil {
			return nil, nil
		}
		t, err := k.Open(ctx, place, id.String(), sealed)
		return ptr(t.Reveal()), err
	}
	if out.Mobile, err = plain(mobilePlace, id, c.mobile); err != nil {
		return out, "", office, err
	}
	if out.Email, err = plain(emailPlace, id, c.email); err != nil {
		return out, "", office, err
	}
	list, err := papers(ctx, q, id)
	if err != nil {
		return out, "", office, err
	}
	for _, p := range list {
		number, err := plain(paperPlace, p.id, p.number)
		if err != nil {
			return out, "", office, err
		}
		if number != nil {
			out.Papers = append(out.Papers, coreapi.ClientPaperNumber{Id: p.id, Number: *number})
		}
	}
	return out, c.name, c.office, nil
}

// Contact gives how a client is told something: the phone, the email and the
// language, each empty when it is not known.
func Contact(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (mobile, email personal.Text, language string, err error) {
	c, err := one(ctx, q, id)
	if err != nil || c == nil || c.details.DiedOn != nil { // nobody writes to the dead
		return mobile, email, "", err
	}
	if c.mobile != nil {
		if mobile, err = k.Open(ctx, mobilePlace, id.String(), c.mobile); err != nil {
			return mobile, email, "", err
		}
	}
	if c.email != nil {
		if email, err = k.Open(ctx, emailPlace, id.String(), c.email); err != nil {
			return mobile, email, "", err
		}
	}
	return mobile, email, value(c.details.Language), nil
}

// Speak sets the language in which a client gets messages. The client chooses
// it, so no second person is asked.
func Speak(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, language string) error {
	c, err := held(ctx, tx, id, anyVersion)
	if err != nil || value(c.details.Language) == language {
		return err
	}
	before := c
	c.details.Language = &language
	return c.save(ctx, tx, r, k, &before)
}

// Says is what somebody who is not signed in writes about a client.
type Says struct{ First, Last, Mobile, Email string }

// Same says whether a person is the one who writes this: the names and the
// phone as the branch has them, and the email when it has one.
func Same(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID, s Says) (bool, error) {
	c, err := one(ctx, q, id)
	if err != nil || c == nil || c.details.Person == nil || c.mobile == nil || c.details.DiedOn != nil {
		return false, err
	}
	country, err := (places{}).country(ctx, q, c.office)
	if err != nil {
		return false, err
	}
	number, fits := organisation.PhoneIn(country.Rules, strings.TrimSpace(s.Mobile))
	if !fits || !bytes.Equal(k.SearchValue(mobilePlace, number), c.mobileSearch) {
		return false, nil
	}
	p := c.details.Person
	if names.Normal(s.First) != names.Normal(p.FirstName) || names.Normal(s.Last) != names.Normal(p.LastName) {
		return false, nil
	}
	if s.Email == "" || c.email == nil {
		return true, nil
	}
	email, err := k.Open(ctx, emailPlace, id.String(), c.email)
	return strings.EqualFold(strings.TrimSpace(s.Email), email.Reveal()), err
}

// HasFile says whether a file belongs to a client whom the user may see, and
// whether the trail keeps who looks at it. A photo and a signature are there
// to be looked at all day.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (note bool, name string, office uuid.UUID, err error) {
	if office, err = Place(ctx, q, id); err != nil {
		return false, "", office, err
	}
	there, err := files.Belongs(ctx, q, Record, id, file)
	if err != nil {
		return false, "", office, err
	}
	if !there {
		return false, "", office, record.NotFound
	}
	err = q.QueryRow(ctx, `
		SELECT NOT EXISTS (SELECT FROM clients.paper WHERE client_id = $1 AND $2 = ANY(files) AND kind IN ('photo', 'signature')), name FROM clients.client WHERE id = $1`, id, file).Scan(&note, &name)
	return note, name, office, err
}

// PaperOf says what kind of paper of a client holds a file. It is empty when
// none does.
func PaperOf(ctx context.Context, q database.Querier, id, file uuid.UUID) (kind coreapi.ClientPaperKind, name string, err error) {
	err = q.QueryRow(ctx, `SELECT coalesce((SELECT p.kind FROM clients.paper p WHERE p.client_id = c.id AND $2 = ANY(p.files) LIMIT 1), ''), c.name FROM clients.client c WHERE c.id = $1`, id, file).Scan(&kind, &name)
	return kind, name, err
}

// Notes gives the notes about a client, the newest first. By is the key of a
// user; the caller names the person.
func Notes(ctx context.Context, q database.Querier, id uuid.UUID, cursor *string, most *int) (out coreapi.ClientNoteList, err error) {
	out.Items = []coreapi.ClientNote{}
	if _, err := Place(ctx, q, id); err != nil {
		return out, err
	}
	_, before, err := listing.ReadCursor(cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(most)
	rows, err := q.Query(ctx, `SELECT id, text, user_id, at FROM clients.note WHERE client_id = $1 AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, id, before, limit+1)
	if err != nil {
		return out, err
	}
	if out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (n coreapi.ClientNote, err error) {
		var by uuid.UUID
		err = r.Scan(&n.Id, &n.Text, &by, &n.At)
		n.By = by.String()
		return n, err
	}); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, nil
}

// fields are the lists of the system that the form of a client uses.
var fields = []string{"gender", "marital_status", "education", "profession", "classification", "income_source", "relationship", "legal_form", "business_line",
	"close_reason", "reject_reason", "withdraw_reason", "group_role", "group_close_reason"}

// Form says what a new client needs in an office.
func Form(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, id uuid.UUID) (out coreapi.ClientForm, err error) {
	if err := reach.Check(ctx, id); err != nil {
		return out, err
	}
	f, err := newForm(ctx, q, k)
	if err != nil {
		return out, err
	}
	country, _, err := f.office(ctx, q, "office", id)
	if err = errors.Join(err, f.err()); err != nil {
		return out, err
	}
	out = coreapi.ClientForm{Today: today, Country: country.Code, PhoneCode: country.Rules.PhoneCode, IdTypes: country.Rules.IdTypes, AddressLevels: country.Rules.AddressLevels,
		Rules: f.rules, Lists: map[string][]string{}, Tables: []coreapi.ClientFormTable{}}
	if out.Languages, _, _, err = organisation.Languages(ctx, q); err != nil {
		return out, err
	}
	for _, name := range fields {
		if values, known := f.lists[name]; known {
			out.Lists[name] = values
		}
	}
	tables, err := products.ClientTables(ctx, q)
	for _, t := range tables {
		out.Tables = append(out.Tables, coreapi.ClientFormTable{Kind: coreapi.ClientFormTableKind(t.Kind), Table: t.ExtraTableValues})
	}
	return out, err
}

// Everybody gives the clients after a key with the names that are compared
// with the watch lists.
func Everybody(ctx context.Context, q database.Querier, after *uuid.UUID, limit int) (out []watch.Subject, last *uuid.UUID, err error) {
	w := where{parts: []string{`c.kind IN ('person', 'company')`, `c.status IN ('pending', 'active')`}}
	if after != nil {
		w.and(`c.id > ?`, *after)
	}
	list, err := read(ctx, q, w.text()+` ORDER BY c.id LIMIT `+strconv.Itoa(limit), w.args...)
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	offices := make([]uuid.UUID, len(list))
	for n, c := range list {
		offices[n] = c.office
	}
	countries, err := organisation.CountryCodes(ctx, q, offices)
	for _, c := range list {
		out = append(out, c.subjects(countries[c.office])...)
	}
	return out, &list[len(list)-1].id, err
}

// target says to which kind of record the extra fields of a client belong.
func target(ctx context.Context, q database.Querier, id uuid.UUID) (c *client, of products.Target, err error) {
	if c, err = one(ctx, q, id); err != nil {
		return nil, "", err
	}
	if c == nil {
		return nil, "", record.NotFound
	}
	of = products.OfClient
	switch c.kind {
	case coreapi.ClientGroupKind:
		of = products.OfGroup
	case coreapi.ClientCenterKind:
		of = products.OfCenter
	}
	return c, of, reach.Check(ctx, c.office)
}

// takes says why nothing can be added to the record.
func (c *client) takes() error {
	switch {
	case c.status == coreapi.ClientMerged:
		return errMerged
	case !c.open():
		return errOver
	}
	return nil
}

// Open gives a client to whose record another module can add something now.
func Open(ctx context.Context, q database.Querier, id uuid.UUID) (Short, error) {
	c, _, err := target(ctx, q, id)
	if err != nil {
		return Short{}, err
	}
	return Short{c.name, c.number, c.kind, c.status, c.office}, c.takes()
}

// Extra gives the extra fields of a client. Some tables are only for persons
// or only for companies.
func Extra(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.ExtraTables, err error) {
	c, of, err := target(ctx, q, id)
	if err != nil {
		return out, err
	}
	if out, err = products.Extra(ctx, q, of, id); err != nil || of != products.OfClient {
		return out, err
	}
	tables, err := products.ClientTables(ctx, q)
	out.Items = slices.DeleteFunc(out.Items, func(t coreapi.ExtraTableValues) bool {
		return !slices.ContainsFunc(tables, func(k products.ClientTable) bool {
			return k.Id == t.Id && (k.Kind == "all" || k.Kind == string(c.kind))
		})
	})
	return out, err
}

// SaveExtra changes the extra fields of a client.
func SaveExtra(ctx context.Context, tx pgx.Tx, r change.Record, id, table, row uuid.UUID, in coreapi.ExtraInput) (int, error) {
	c, of, err := target(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if err := c.takes(); err != nil {
		return 0, err
	}
	if of == products.OfClient {
		shown, err := Extra(ctx, tx, id)
		if err != nil {
			return 0, err
		}
		if !slices.ContainsFunc(shown.Items, func(t coreapi.ExtraTableValues) bool { return t.Id == table }) {
			return 0, record.NotFound
		}
	}
	return products.SaveExtra(ctx, tx, r, of, c.office, id, table, row, in)
}
