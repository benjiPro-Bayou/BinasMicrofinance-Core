package matching

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// writer gives amounts as their currency writes them.
func writer(ctx context.Context, q database.Querier) func(d decimal.Decimal, code string) (string, error) {
	known := map[string]money.Currency{}
	return func(d decimal.Decimal, code string) (string, error) {
		if _, there := known[code]; !there {
			c, err := organisation.Currency(ctx, q, code)
			if err != nil {
				return "", err
			}
			known[code] = c
		}
		return d.StringFixed(int32(known[code].Decimals())), nil
	}
}

// lines reads lines of both sides with the names of what they point to. $1 is
// the business date.
func lines(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.MatchingLine, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT l.id, l.version, l.source_id, s.name, s.currency, l.side, l.date, l.amount, l.reference, l.description, l.number, l.office_id, l.entry_id, l.entry_number, l.owner_id, l.due_on, l.match_id,
			$1::date - l.date, l.match_id IS NULL AND l.due_on < $1
		FROM matching.line l JOIN matching.source s ON s.id = l.source_id WHERE `+where, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	write := writer(ctx, q)
	var amounts []decimal.Decimal
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l coreapi.MatchingLine, err error) {
		var entry *uuid.UUID
		var number *int64
		var amount decimal.Decimal
		err = r.Scan(&l.Id, &l.Version, &l.Source.Id, &l.Source.Name, &l.Currency, &l.Side, &l.Date, &amount, &l.Reference, &l.Description, &l.Number, &l.Office.Id, &entry, &number, &l.Owner.Id, &l.DueOn, &l.MatchId,
			&l.Days, &l.Late)
		if entry != nil && number != nil {
			l.Entry = &coreapi.LedgerBooked{Id: *entry, Number: *number}
		}
		l.Direction = coreapi.MoneyIn
		if amount.IsNegative() {
			l.Direction = coreapi.MoneyOut
		}
		ids, amounts = append(ids, l.Office.Id, l.Owner.Id), append(amounts, amount.Abs())
		return l, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		l := &list[n]
		l.Office.Name, l.Owner.Name = names[l.Office.Id], names[l.Owner.Id]
		if l.Amount, err = write(amounts[n], l.Currency); err != nil {
			return nil, err
		}
	}
	if list == nil {
		list = []coreapi.MatchingLine{}
	}
	return list, nil
}

// Lines lists one side of an account: what is open, the earliest last day
// first, or what is matched, the newest first.
func Lines(ctx context.Context, q database.Querier, p coreapi.ListMatchingLinesParams) (coreapi.MatchingLineList, error) {
	out := coreapi.MatchingLineList{Items: []coreapi.MatchingLine{}}
	if _, err := theSource(ctx, q, p.Source); err != nil {
		return out, err
	}
	var at *day.Date
	sort, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		d, err := day.Parse(sort)
		if err != nil {
			return out, listing.ErrCursor
		}
		at = &d
	}
	limit := listing.Limit(p.Limit)
	where := `l.source_id = $2 AND l.side = $3 AND ($6::uuid IS NULL OR l.owner_id = $6)
		AND NOT EXISTS (SELECT FROM unnest($7::text[]) w WHERE strpos(lower(concat_ws(' ', l.reference, l.number, l.description, l.entry_number, trim_scale(abs(l.amount)))), w) = 0)`
	state := coreapi.ListMatchingLinesParamsStateMatchingOpen
	if p.State != nil {
		state = *p.State
	}
	switch state {
	case coreapi.ListMatchingLinesParamsStateMatchingDone:
		where += ` AND l.match_id IS NOT NULL AND ($4::date IS NULL OR (l.date, l.id) < ($4, $5::uuid)) ORDER BY l.date DESC, l.id DESC LIMIT $8`
	case coreapi.ListMatchingLinesParamsStateMatchingLate:
		where += ` AND l.match_id IS NULL AND l.due_on < $1 AND ($4::date IS NULL OR (l.due_on, l.id) > ($4, $5::uuid)) ORDER BY l.due_on, l.id LIMIT $8`
	default:
		where += ` AND l.match_id IS NULL AND ($4::date IS NULL OR (l.due_on, l.id) > ($4, $5::uuid)) ORDER BY l.due_on, l.id LIMIT $8`
	}
	if out.Items, err = lines(ctx, q, where, p.Source, p.Side, at, after, p.Owner, listing.Words(p.Search), limit+1); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		sort := last.DueOn
		if state == coreapi.ListMatchingLinesParamsStateMatchingDone {
			sort = last.Date
		}
		out.Next = listing.Cursor{Sort: sort.String(), ID: last.Id}.Text()
	}
	return out, nil
}

func readLine(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.MatchingLine, error) {
	list, err := lines(ctx, q, `l.id = $2`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	_, err = theSource(ctx, q, list[0].Source.Id)
	return &list[0], err
}

// Line gives one line with what lies nearest to it on the other side: the same
// amount, and then the nearest day.
func Line(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.MatchingLineFull, error) {
	out := coreapi.MatchingLineFull{Proposals: []coreapi.MatchingLine{}}
	l, err := readLine(ctx, q, id)
	if err == nil && l == nil {
		err = record.NotFound
	}
	if err != nil {
		return out, err
	}
	if out.Line = *l; l.MatchId != nil {
		return out, nil
	}
	out.Proposals, err = lines(ctx, q, `l.source_id = $2 AND l.side <> $3 AND l.match_id IS NULL AND l.amount = (SELECT amount FROM matching.line WHERE id = $4)
		ORDER BY abs(l.date - $5::date), l.id LIMIT 10`, l.Source.Id, l.Side, id, l.Date)
	return out, err
}

func SaveLine(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.MatchingLineInput) (int, error) {
	l, err := open(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if in.DueOn.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("due_on", "due_past", "the last day is today or later")
	}
	if err := organisation.OfficerFor(ctx, tx, "owner_id", in.OwnerId, l.Office.Id); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: lineRecord, ID: id, Office: l.Office.Id}, in.Version, byConstraint,
		func() (*coreapi.MatchingLine, error) { return readLine(ctx, tx, id) }, func() error {
			done, err := tx.Exec(ctx, `UPDATE matching.line SET owner_id = $3, due_on = $4, change_id = $5, version = version + 1 WHERE id = $1 AND version = $2 AND match_id IS NULL`,
				id, in.Version, in.OwnerId, in.DueOn, c.ID)
			if err == nil && done.RowsAffected() == 0 {
				err = record.ErrVersion
			}
			return err
		})
}

// open gives a line that is not matched yet.
func open(ctx context.Context, tx pgx.Tx, id uuid.UUID) (coreapi.MatchingLine, error) {
	l, err := readLine(ctx, tx, id)
	switch {
	case err != nil:
		return coreapi.MatchingLine{}, err
	case l == nil:
		return coreapi.MatchingLine{}, record.NotFound
	case l.MatchId != nil:
		return coreapi.MatchingLine{}, errMatched
	}
	return *l, nil
}

// Row is a line of a statement, as a file brings it.
type Row struct {
	Source              uuid.UUID
	Number, Description string
	Date                day.Date
	Reference           *string
	In, Out             decimal.Decimal
	Balance             *decimal.Decimal
}

// AddRow keeps one line of a statement.
func AddRow(ctx context.Context, tx pgx.Tx, c change.Record, r Row) (uuid.UUID, error) {
	var id uuid.UUID
	s, err := theSource(ctx, tx, r.Source)
	if err != nil {
		return id, err
	}
	switch {
	case s.Status != coreapi.MatchingSourceStatusActive:
		return id, errSourceClosed
	case r.In.IsNegative() || r.Out.IsNegative() || r.In.IsZero() == r.Out.IsZero():
		return id, httpapi.Wrong("in", "amount_wrong", "write one amount above zero, as money in or as money out")
	case c.BusinessDate.Before(r.Date):
		return id, httpapi.Wrong("date", "date_later", "the day is not after the business date")
	case r.Date.Before(s.StartsOn):
		return id, httpapi.Wrong("date", "statement_too_early", "statements of this account begin on "+s.StartsOn.String())
	case len(r.Number) > 60:
		return id, httpapi.Wrong("number", "text_long", "the number has at most 60 signs")
	case r.Reference != nil && len(*r.Reference) > 100:
		return id, httpapi.Wrong("reference", "text_long", "the reference has at most 100 signs")
	case len([]rune(r.Description)) > 300:
		return id, httpapi.Wrong("description", "text_long", "the description has at most 300 signs")
	}
	currency, err := organisation.Currency(ctx, tx, s.Currency)
	if err != nil {
		return id, err
	}
	amount, err := money.FromDecimal(r.In.Sub(r.Out), currency)
	if err != nil {
		return id, httpapi.Wrong("in", "amount_wrong", "this currency has fewer decimals")
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO matching.line (source_id, side, date, amount, reference, description, number, balance, office_id, owner_id, due_on, change_id)
		VALUES ($1, 'statement', $2, $3::numeric, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
		r.Source, r.Date, amount.Decimal().String(), r.Reference, r.Description, r.Number, r.Balance, s.Office.Id, s.Owner.Id, s.due(c, r.Date), c.ID).Scan(&id)
	if err != nil {
		return id, inWords(err)
	}
	l, err := readLine(ctx, tx, id)
	if err != nil {
		return id, err
	}
	return id, audit.Changed(ctx, tx, c, audit.Line{Record: lineRecord, ID: id, Office: s.Office.Id, New: l})
}

// Found counts the lines of a file and adds up what came in and went out.
func Found(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, in, out decimal.Decimal, err error) {
	err = q.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount) FILTER (WHERE amount > 0), 0), coalesce(-sum(amount) FILTER (WHERE amount < 0), 0) FROM matching.line WHERE id = ANY($1)`, ids).Scan(&n, &in, &out)
	return n, in, out, err
}

// due is the last day to find out what a line is. An old line that comes
// today gets its days from today.
func (s source) due(c change.Record, date day.Date) day.Date {
	if date.Before(c.BusinessDate) {
		date = c.BusinessDate
	}
	return date.Add(s.Days)
}

const atOnce = 5000

// keep writes lines of the books that are not here yet.
func (s source) keep(ctx context.Context, tx pgx.Tx, c change.Record, list []ledger.BookLine) (int, error) {
	entries, offices := make([]uuid.UUID, len(list)), make([]uuid.UUID, len(list))
	numbers, numbersOf := make([]int, len(list)), make([]int64, len(list))
	dates, dues := make([]day.Date, len(list)), make([]day.Date, len(list))
	amounts, references, texts := make([]string, len(list)), make([]*string, len(list)), make([]string, len(list))
	for n, l := range list {
		entries[n], offices[n], numbers[n], numbersOf[n], dates[n], dues[n] = l.Entry, l.Office, l.Line, l.Number, l.Date, s.due(c, l.Date)
		amounts[n], references[n], texts[n] = l.Amount.String(), l.Reference, l.Description
	}
	done, err := tx.Exec(ctx, `
		INSERT INTO matching.line (source_id, side, date, amount, reference, description, office_id, entry_id, entry_line, entry_number, owner_id, due_on, change_id)
		SELECT $1, 'books', x.date, x.amount::numeric, x.reference, x.text, x.office, x.entry, x.line, x.number, $2, x.due, $3
		FROM unnest($4::uuid[], $5::int[], $6::bigint[], $7::date[], $8::date[], $9::text[], $10::text[], $11::text[], $12::uuid[]) AS x (entry, line, number, date, due, amount, reference, text, office)
		ON CONFLICT (entry_id, entry_line) WHERE side = 'books' DO NOTHING`,
		s.Id, s.Owner.Id, c.ID, entries, numbers, numbersOf, dates, dues, amounts, references, texts, offices)
	return int(done.RowsAffected()), err
}

// collect takes over what was booked since the last time.
func (s source) collect(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
	places, err := s.offices(ctx, tx)
	if err != nil {
		return 0, err
	}
	since := time.Unix(0, 0)
	if s.collected != nil {
		// What was being booked then was not there yet.
		since = s.collected.Add(-time.Hour)
	}
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return 0, err
	}
	var last *ledger.BookLine
	added := 0
	for {
		list, err := ledger.LinesSince(ctx, tx, s.Account.Id, places, s.Currency, s.StartsOn, since, last, atOnce)
		if err != nil {
			return added, err
		}
		n, err := s.keep(ctx, tx, c, list)
		if err != nil {
			return added, err
		}
		if added += n; len(list) < atOnce {
			break
		}
		last = &list[len(list)-1]
	}
	_, err = tx.Exec(ctx, `UPDATE matching.source SET collected_at = $2 WHERE id = $1`, s.Id, now)
	return added, err
}

// What fits without a doubt is the same amount with the same reference within
// ten days, or the same amount within three days when one side has no
// reference. When a line fits two others, a person decides. So each line looks
// for two at most: thousands of equal amounts a day must not be laid beside
// each other. The order only leads the database to the right index, also
// before it has counted the lines of a new file.
const (
	sameReference = `SELECT o.id FROM matching.line o WHERE o.source_id = $1 AND o.side = '%[2]s' AND o.match_id IS NULL AND NOT o.by_hand AND o.amount = %[1]s.amount
			AND %[1]s.reference_key <> '' AND o.reference_key = %[1]s.reference_key AND o.date BETWEEN %[1]s.date - 10 AND %[1]s.date + 10 ORDER BY o.reference_key, o.date`
	noReference = `(SELECT o.id FROM matching.line o WHERE o.source_id = $1 AND o.side = '%[2]s' AND o.match_id IS NULL AND NOT o.by_hand AND o.amount = %[1]s.amount
			AND %[1]s.reference_key = '' AND o.date BETWEEN %[1]s.date - 3 AND %[1]s.date + 3 ORDER BY o.reference_key, o.date LIMIT 2)
		UNION ALL (SELECT o.id FROM matching.line o WHERE o.source_id = $1 AND o.side = '%[2]s' AND o.match_id IS NULL AND NOT o.by_hand AND o.amount = %[1]s.amount
			AND %[1]s.reference_key <> '' AND o.reference_key = '' AND o.date BETWEEN %[1]s.date - 3 AND %[1]s.date + 3 ORDER BY o.reference_key, o.date LIMIT 2)`
)

// fits writes the query for the lines that have exactly one other, which has
// only them as well.
func fits(other string) string {
	// Two others with its reference are better than one without any.
	free := func(line, side string) string {
		if other == sameReference {
			return ""
		}
		return ` AND NOT EXISTS (` + fmt.Sprintf(sameReference, line, side) + `)`
	}
	return `WITH one AS (
		SELECT s.id AS statement, x.ids[1] AS book
		FROM matching.line s, LATERAL (SELECT array_agg(id) AS ids FROM (` + fmt.Sprintf(other, "s", "books") + ` LIMIT 2) y) x
		WHERE s.source_id = $1 AND s.side = 'statement' AND s.match_id IS NULL AND NOT s.by_hand AND cardinality(x.ids) = 1` + free("s", "books") + `
	)
	SELECT one.statement, one.book FROM one JOIN matching.line b ON b.id = one.book WHERE (SELECT count(*) FROM (` + fmt.Sprintf(other, "b", "statement") + ` LIMIT 2) y) = 1` + free("b", "statement")
}

func (s source) matchAll(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
	first, err := s.tieAll(ctx, tx, c, fits(sameReference))
	if err != nil {
		return 0, err
	}
	second, err := s.tieAll(ctx, tx, c, fits(noReference))
	return first + second, err
}

func (s source) tieAll(ctx context.Context, tx pgx.Tx, c change.Record, sql string) (int, error) {
	rows, err := tx.Query(ctx, sql, s.Id)
	if err != nil {
		return 0, err
	}
	type pair struct{ Statement, Book uuid.UUID }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pair])
	if err != nil {
		return 0, err
	}
	// There can be a hundred thousand a day. The match itself says who made it
	// and when, so the audit trail has one line for all of them.
	for some := range slices.Chunk(list, atOnce) {
		ids, matches := make([]uuid.UUID, 0, 2*len(some)), make([]uuid.UUID, 0, 2*len(some))
		for _, p := range some {
			id, err := uuid.NewV7()
			if err != nil {
				return 0, err
			}
			ids, matches = append(ids, p.Statement, p.Book), append(matches, id, id)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO matching.match (id, source_id, automatic, change_id) SELECT DISTINCT x, $1::uuid, true, $2::uuid FROM unnest($3::uuid[]) x`, s.Id, c.ID, matches); err != nil {
			return 0, err
		}
		done, err := tx.Exec(ctx, `UPDATE matching.line l SET match_id = x.match, change_id = $1, version = version + 1 FROM unnest($2::uuid[], $3::uuid[]) AS x (id, match) WHERE l.id = x.id AND l.match_id IS NULL`, c.ID, ids, matches)
		if err != nil {
			return 0, err
		}
		if int(done.RowsAffected()) != len(ids) {
			return 0, errMatched
		}
	}
	return len(list), nil
}

// tie makes a match that a person chose, of lines that nobody else can change now.
func (s source) tie(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID, comment string) (uuid.UUID, error) {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO matching.match (source_id, automatic, comment, change_id) VALUES ($1, false, $2, $3) RETURNING id`, s.Id, comment, c.ID).Scan(&id); err != nil {
		return id, err
	}
	done, err := tx.Exec(ctx, `UPDATE matching.line SET match_id = $1, change_id = $2, version = version + 1 WHERE id = ANY($3) AND match_id IS NULL`, id, c.ID, ids)
	if err != nil {
		return id, err
	}
	if int(done.RowsAffected()) != len(ids) {
		return id, errMatched
	}
	m, err := match(ctx, tx, id)
	if err != nil {
		return id, err
	}
	return id, audit.Changed(ctx, tx, c, audit.Line{Record: matchRecord, ID: id, Office: s.Office.Id, New: m})
}

// work holds an account, so that two people do not match its lines at once.
func work(ctx context.Context, tx pgx.Tx, id uuid.UUID) (source, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM matching.source WHERE id = $1 FOR UPDATE`, id); err != nil {
		return source{}, err
	}
	s, err := theSource(ctx, tx, id)
	if err == nil && s.Status != coreapi.MatchingSourceStatusActive {
		err = errSourceClosed
	}
	return s, err
}

// Run takes over what was booked and ties what fits.
func Run(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) (coreapi.MatchingRun, error) {
	var out coreapi.MatchingRun
	s, err := work(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if out.Collected, err = s.collect(ctx, tx, c); err != nil {
		return out, err
	}
	if out.Matched, err = s.matchAll(ctx, tx, c); err != nil {
		return out, err
	}
	return out, audit.Changed(ctx, tx, c, audit.Line{Record: sourceRecord, ID: id, Office: s.Office.Id, New: map[string]any{"name": s.Name, "collected": out.Collected, "matched": out.Matched}})
}

// Night does the same for every account.
func Night(ctx context.Context, tx pgx.Tx, c change.Record) error {
	rows, err := tx.Query(ctx, `SELECT id FROM matching.source WHERE status = 'active' ORDER BY id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := Run(ctx, tx, c, id); err != nil {
			return err
		}
	}
	return nil
}

func match(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.MatchingMatch, error) {
	var m coreapi.MatchingMatch
	var by uuid.UUID
	var kind string
	var office uuid.UUID
	err := q.QueryRow(ctx, `SELECT m.id, m.source_id, s.name, s.office_id, m.automatic, m.comment, c.actor_kind, c.actor_id, c.recorded_at, m.undone_by IS NOT NULL
		FROM matching.match m JOIN matching.source s ON s.id = m.source_id JOIN platform.change c ON c.id = m.change_id WHERE m.id = $1`, id).
		Scan(&m.Id, &m.Source.Id, &m.Source.Name, &office, &m.Automatic, &m.Comment, &kind, &by, &m.At, &m.Undone)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if m.By = ledger.BySystem; kind == "user" {
		m.By = by.String()
	}
	m.Lines, err = lines(ctx, q, `l.match_id = $2 ORDER BY l.side DESC, l.date, l.id`, id)
	if err != nil {
		return nil, err
	}
	return &m, reach.Check(ctx, office)
}

func Match(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.MatchingMatch, error) {
	m, err := match(ctx, q, id)
	if err == nil && m == nil {
		err = record.NotFound
	}
	if err != nil {
		return coreapi.MatchingMatch{}, err
	}
	return *m, nil
}

// Tie matches lines that a person chose. What came in and went out must be the
// same on both sides. Lines of one side alone fit when they are zero together,
// for example an entry and its reversal.
func Tie(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.MatchingMatchInput) (coreapi.MatchingMatchDone, error) {
	var none coreapi.MatchingMatchDone
	if err := record.Texts(map[string]*string{"comment": &in.Comment}); err != nil {
		return none, err
	}
	s, err := work(ctx, tx, in.SourceId)
	if err != nil {
		return none, err
	}
	ids := slices.Clone(in.Lines)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	if ids = slices.Compact(ids); len(ids) != len(in.Lines) {
		return none, httpapi.Wrong("lines", "field_wrong", "a line is there twice")
	}
	var there, done int
	var difference decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT count(*), count(match_id), coalesce(sum(CASE side WHEN 'statement' THEN amount ELSE -amount END), 0) FROM matching.line WHERE id = ANY($1) AND source_id = $2`, ids, in.SourceId).
		Scan(&there, &done, &difference); err != nil {
		return none, err
	}
	switch {
	case there != len(ids):
		return none, record.NotFound
	case done > 0:
		return none, errMatched
	case !difference.IsZero():
		return none, errSums
	}
	id, err := s.tie(ctx, tx, c, ids, in.Comment)
	return coreapi.MatchingMatchDone{Id: id}, err
}

// Untie opens the lines of a match again. The system leaves them to a person
// from then on.
func Untie(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) error {
	if err := record.Texts(map[string]*string{"comment": &reason}); err != nil {
		return err
	}
	m, err := Match(ctx, tx, id)
	if err != nil {
		return err
	}
	s, err := theSource(ctx, tx, m.Source.Id)
	if err != nil {
		return err
	}
	done, err := tx.Exec(ctx, `UPDATE matching.match SET undone_by = $2 WHERE id = $1 AND undone_by IS NULL`, id, c.ID)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return errUndone
	}
	if _, err := tx.Exec(ctx, `UPDATE matching.line SET match_id = NULL, by_hand = true, due_on = greatest(due_on, $3), change_id = $2, version = version + 1 WHERE match_id = $1`, id, c.ID, s.due(c, c.BusinessDate)); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: matchRecord, ID: id, Office: s.Office.Id, Old: m, New: map[string]any{"undone": true, "comment": reason}})
}

// Book makes the entry that the books do not have for a line of a statement,
// and matches both. Without an account, the money waits as a suspense item
// with the same owner and last day.
func Book(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.MatchingBookInput) (coreapi.LedgerBooked, error) {
	var none coreapi.LedgerBooked
	if err := record.Texts(map[string]*string{"comment": &in.Comment}); err != nil {
		return none, err
	}
	l, err := open(ctx, tx, id)
	if err != nil {
		return none, err
	}
	if l.Side != coreapi.StatementSide {
		return none, problem("only_statement", "only a line of a statement can be booked")
	}
	s, err := work(ctx, tx, l.Source.Id)
	if err != nil {
		return none, err
	}
	if l.Version != in.Version {
		return none, record.Changed
	}
	reference := l.Reference
	if reference == nil {
		reference = l.Number
	}
	if r := []rune(*reference); len(r) > 60 {
		short := string(r[:60])
		reference = &short
	}
	var booked coreapi.LedgerBooked
	if in.AccountId == nil {
		due := l.DueOn
		if due.Before(c.BusinessDate) {
			due = s.due(c, c.BusinessDate)
		}
		known := in.Comment
		x, err := ledger.PutAside(ctx, tx, c, coreapi.SuspenseInput{OfficeId: s.Office.Id, Currency: s.Currency, Direction: l.Direction, Amount: l.Amount, AccountId: s.Account.Id,
			ReceivedOn: l.Date, Reference: reference, Known: known, OwnerId: l.Owner.Id, DueOn: due})
		if err != nil {
			return none, err
		}
		booked = x.Entry
	} else {
		here, there := []coreapi.LedgerPart{{AccountId: s.Account.Id, Amount: l.Amount}}, []coreapi.LedgerPart{{AccountId: *in.AccountId, Amount: l.Amount}}
		e := coreapi.LedgerEntryInput{OfficeId: s.Office.Id, Currency: s.Currency, Reference: reference, Comment: &in.Comment, Debit: here, Credit: there}
		if l.Direction == coreapi.MoneyOut {
			e.Debit, e.Credit = there, here
		}
		if booked, err = ledger.Book(ctx, tx, c, e); err != nil {
			var p httpapi.Problem
			if errors.As(err, &p) && p.Field != "" {
				p.Field = "account_id"
				return none, p
			}
			return none, err
		}
	}
	mine, err := ledger.LinesOf(ctx, tx, booked.Id, s.Account.Id)
	if err != nil {
		return none, err
	}
	if _, err := s.keep(ctx, tx, c, mine); err != nil {
		return none, err
	}
	rows, err := tx.Query(ctx, `SELECT id FROM matching.line WHERE entry_id = $1 AND source_id = $2`, booked.Id, s.Id)
	if err != nil {
		return none, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return none, err
	}
	_, err = s.tie(ctx, tx, c, append(ids, id), in.Comment)
	return booked, err
}

// Source gives an account with the balances of both sides. What is open
// explains the difference; what is left over nobody can explain.
func Source(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.MatchingSourceFull, error) {
	var out coreapi.MatchingSourceFull
	s, err := theSource(ctx, q, id)
	if err != nil {
		return out, err
	}
	out.Source = s.MatchingSource
	if out.Until, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	places, err := s.offices(ctx, q)
	if err != nil {
		return out, err
	}
	var statement *decimal.Decimal
	var from day.Date
	err = q.QueryRow(ctx, `SELECT balance, date FROM matching.line WHERE source_id = $1 AND balance IS NOT NULL ORDER BY date DESC, id DESC LIMIT 1`, id).Scan(&statement, &from)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if statement != nil {
		out.Until = from
	}
	books, err := ledger.BalanceAt(ctx, q, s.Account.Id, places, s.Currency, out.Until)
	if err != nil {
		return out, err
	}
	var openStatement, openBooks decimal.Decimal
	// A line that is matched with one of a later day is still open on this one.
	if err := q.QueryRow(ctx, `
		SELECT coalesce(sum(l.amount) FILTER (WHERE l.side = 'statement'), 0), coalesce(sum(l.amount) FILTER (WHERE l.side = 'books'), 0)
		FROM matching.line l WHERE l.source_id = $1 AND l.date <= $2 AND (l.match_id IS NULL OR l.date > $2::date - 60 AND EXISTS (SELECT FROM matching.line x WHERE x.match_id = l.match_id AND x.date > $2))`, id, out.Until).
		Scan(&openStatement, &openBooks); err != nil {
		return out, err
	}
	write := writer(ctx, q)
	for _, x := range []struct {
		to   *string
		from decimal.Decimal
	}{{&out.Books, books}, {&out.OpenStatement, openStatement}, {&out.OpenBooks, openBooks}} {
		if *x.to, err = write(x.from, s.Currency); err != nil {
			return out, err
		}
	}
	if statement != nil {
		texts := [2]string{}
		for n, d := range []decimal.Decimal{*statement, statement.Sub(openStatement).Sub(books.Sub(openBooks))} {
			if texts[n], err = write(d, s.Currency); err != nil {
				return out, err
			}
		}
		out.Statement, out.Unexplained = &texts[0], &texts[1]
	}
	return out, nil
}
