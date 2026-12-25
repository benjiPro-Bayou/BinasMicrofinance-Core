package authority

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/sheet"
)

const filePlace = "authority.report.file"

// A file lies in the database, so it cannot be of any size.
const largest = 5 << 20

func reportList(ctx context.Context, q database.Querier, rest string, args ...any) ([]coreapi.AuthorityReport, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT x.id, x.form_id, f.name, f.goes_to, x.from_day, x.until_day, x.due_on, x.state, x.version, v.count, x.state = 'sent' AND v.newest IS DISTINCT FROM 'sent'
		FROM authority.report x JOIN authority.form f ON f.id = x.form_id,
			LATERAL (SELECT count(*), (array_agg(state ORDER BY number DESC))[1] AS newest FROM authority.version WHERE report_id = x.id) v `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.AuthorityReport, err error) {
		err = r.Scan(&x.Id, &x.Form.Id, &x.Form.Name, &x.GoesTo, &x.From, &x.Until, &x.DueOn, &x.State, &x.Version, &x.Versions, &x.Correcting)
		x.Late = x.State != coreapi.DueSent && x.DueOn.Before(today)
		return x, err
	})
}

// Reports gives what the authority waits for, by the last day, or what it has.
func Reports(ctx context.Context, q database.Querier, p coreapi.ListAuthorityReportsParams) (out coreapi.AuthorityReportList, err error) {
	out.Items = []coreapi.AuthorityReport{}
	if err := whole(ctx); err != nil {
		return out, err
	}
	where, order, next := `WHERE x.state <> 'sent' AND f.active`, ` ORDER BY x.due_on, x.id`, ` AND (x.due_on, x.id) > (SELECT due_on, id FROM authority.report WHERE id = $1)`
	if value(p.List) == coreapi.DueListSent {
		where, order, next = `WHERE x.state = 'sent'`, ` ORDER BY x.until_day DESC, x.id DESC`, ` AND (x.until_day, x.id) < (SELECT until_day, id FROM authority.report WHERE id = $1)`
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after == nil {
		next = ` AND $1::uuid IS NULL`
	}
	limit := listing.Limit(p.Limit)
	list, err := reportList(ctx, q, where+next+` AND ($2::uuid IS NULL OR x.form_id = $2)`+order+fmt.Sprintf(` LIMIT %d`, limit+1), after, p.Form)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	out.Items = append(out.Items, list...)
	return out, nil
}

func Numbers(ctx context.Context, q database.Querier) (out coreapi.AuthorityNumbers, err error) {
	if err := whole(ctx); err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	err = q.QueryRow(ctx, `
		SELECT r.*, d.* FROM
			(SELECT count(*) FILTER (WHERE x.state <> 'sent' AND f.active AND x.until_day < $1), count(*) FILTER (WHERE x.state <> 'sent' AND f.active AND x.due_on < $1),
				count(*) FILTER (WHERE x.state = 'sent' AND EXISTS (SELECT FROM authority.version v WHERE v.report_id = x.id AND v.sent_on > $1::date - 90))
				FROM authority.report x JOIN authority.form f ON f.id = x.form_id) r,
			(SELECT count(*) FILTER (WHERE state = 'warning'), count(*) FILTER (WHERE state = 'broken')
				FROM (SELECT DISTINCT ON (d.ratio_id) d.state FROM authority.ratio_day d JOIN authority.ratio a ON a.id = d.ratio_id AND a.active ORDER BY d.ratio_id, d.on_day DESC) l) d`,
		today).Scan(&out.Open, &out.Late, &out.Sent, &out.Warnings, &out.Broken)
	return out, err
}

// Report gives one report with every version that was made of it.
func (m Module) Report(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.AuthorityReportFull, err error) {
	if err := whole(ctx); err != nil {
		return out, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	list, err := reportList(ctx, q, `WHERE x.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	out.Report = list[0]
	if err := q.QueryRow(ctx, `SELECT questions FROM authority.form WHERE id = $1`, out.Report.Form.Id).Scan(&out.Questions); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT number, state, reason, made_by, made_at, name, checks, sent_on, receipt, change_id, coalesce(approval_id, change_id) FROM authority.version WHERE report_id = $1 ORDER BY number DESC`, id)
	if err != nil {
		return out, err
	}
	var changes []uuid.UUID
	out.Versions = []coreapi.AuthorityVersion{}
	made, approved := []uuid.UUID{}, []uuid.UUID{}
	for rows.Next() {
		var v coreapi.AuthorityVersion
		var by, first, second uuid.UUID
		if err := rows.Scan(&v.Number, &v.State, &v.Reason, &by, &v.MadeAt, &v.File, &v.Checks, &v.SentOn, &v.Receipt, &first, &second); err != nil {
			return out, err
		}
		v.Mine = by == me.ID
		made, approved, changes = append(made, by), append(approved, second), append(changes, first, second)
		out.Versions = append(out.Versions, v)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	names, err := access.Names(ctx, q, made)
	if err != nil {
		return out, err
	}
	who, err := m.Made(ctx, q, changes)
	for n := range out.Versions {
		v := &out.Versions[n]
		v.MadeBy = names[made[n]]
		if by := who[approved[n]].ApprovedBy; len(by) > 0 {
			v.ApprovedBy = &by[len(by)-1]
		}
	}
	return out, err
}

// File is a file that was made and not kept yet.
type File struct {
	number  int
	name    string
	content []byte
	checks  []coreapi.AuthorityCheck
}

// Prepare makes the file of a report from the books and asks the checks. It
// happens before the change, because a ready report can take long.
func (m Module) Prepare(ctx context.Context, i *program.Institution, id uuid.UUID, in coreapi.AuthorityReportInput) (out File, err error) {
	if err := whole(ctx); err != nil {
		return out, err
	}
	q := i.Pool
	list, err := reportList(ctx, q, `WHERE x.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	x := list[0]
	if x.Version != in.Version {
		return out, record.Changed
	}
	found, err := forms(ctx, q, `WHERE id = $1`, x.Form.Id)
	if err != nil {
		return out, err
	}
	f := found[0]
	if len(in.Answers) != len(f.Questions) {
		return out, httpapi.Wrong("answers", "answers_missing", "answer every question")
	}
	currency, err := ledger.Base(ctx, q)
	if err != nil {
		return out, err
	}
	out.number = x.Versions + 1
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	out.checks = append(out.checks, coreapi.AuthorityCheck{Kind: coreapi.CheckPeriodOver, Ok: x.Until.Before(today)})
	if f.Closed {
		closed, err := ledger.AllClosed(ctx, q, x.Until)
		if err != nil {
			return out, err
		}
		out.checks = append(out.checks, coreapi.AuthorityCheck{Kind: coreapi.CheckBooksClosed, Ok: closed})
	}
	kind := ".csv"
	if f.File == coreapi.AuthorityExcel {
		kind = ".xlsx"
	}
	out.name = fmt.Sprintf("%s %s v%d%s", f.Name, x.Until, out.number, kind)
	if f.ReportId != nil {
		made, err := m.Reports.Whole(ctx, i, *f.ReportId, x.From, x.Until, currency.Code(), coreapi.ReportFileInputForm(f.File))
		if errors.Is(err, record.NotFound) {
			err = problem("ready_report_not_yours", "the ready report behind it is switched off, or your role may not see it")
		}
		if err != nil {
			return out, err
		}
		out.content = made.Content
	} else if out.content, err = f.write(ctx, q, x, &out, currency); err != nil {
		return out, err
	}
	for n, text := range f.Questions {
		out.checks = append(out.checks, coreapi.AuthorityCheck{Kind: coreapi.CheckQuestion, Text: &text, Ok: in.Answers[n]})
	}
	if len(out.content) > largest {
		return out, problem("report_large", "this file is larger than 5 MB; take a report with sums")
	}
	return out, nil
}

// write makes the file from the lines of the form.
func (f form) write(ctx context.Context, q database.Querier, x coreapi.AuthorityReport, out *File, currency money.Currency) ([]byte, error) {
	b := books{currency: currency, ratios: map[uuid.UUID]decimal.Decimal{}}
	var err error
	if b.held, err = ledger.BooksAt(ctx, q, currency.Code(), x.From, x.Until); err != nil {
		return nil, err
	}
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return nil, err
	}
	table := sheet.Table{Columns: []sheet.Column{{Name: "Line", Type: "whole"}, {Name: "Text", Type: "text"}, {Name: "Figure", Type: "number"}}}
	sums := make([]decimal.Decimal, len(f.Lines))
	for n, l := range f.Lines {
		places := int32(currency.Decimals())
		if p := l.Parts[0]; p.RatioId != nil {
			var percent *decimal.Decimal
			err := q.QueryRow(ctx, `SELECT percent FROM authority.ratio_day WHERE ratio_id = $1 AND on_day <= $2 AND on_day >= $3 ORDER BY on_day DESC LIMIT 1`, *p.RatioId, x.Until, x.From).Scan(&percent)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && percent == nil {
				return nil, problem("ratio_not_kept", "a ratio in this report has no figure in this period")
			}
			if err != nil {
				return nil, err
			}
			b.ratios[*p.RatioId], places = *percent, 2
		}
		sums[n] = b.sum(l.Parts).Round(places)
		number, text, figure := strconv.Itoa(n+1), l.Text, sums[n].StringFixed(places)
		table.Rows = append(table.Rows, []*string{&number, &text, &figure})
	}
	for _, e := range f.Equal {
		a, b := sums[e.First-1], sums[e.Second-1]
		text := fmt.Sprintf("%s: %s, %s: %s", f.Lines[e.First-1].Text, a.StringFixed(2), f.Lines[e.Second-1].Text, b.StringFixed(2))
		out.checks = append(out.checks, coreapi.AuthorityCheck{Kind: coreapi.CheckLinesEqual, Text: &text, Ok: a.Equal(b)})
	}
	return sheet.Write(string(f.File), []sheet.Fact{{Name: "Report", Value: f.Name}, {Name: "For", Value: f.GoesTo}, {Name: "Institution", Value: i.Name}, {Name: "From", Value: x.From.String()}, {Name: "Until", Value: x.Until.String()},
		{Name: "Currency", Value: currency.Code()}, {Name: "Version", Value: strconv.Itoa(out.number)}}, table)
}

func reportLine(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	list, err := reportList(ctx, q, `WHERE x.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	x := list[0]
	values := map[string]any{"name": x.Form.Name + ", " + x.Until.Words(), "goes_to": x.GoesTo, "due_on": x.DueOn, "state": x.State}
	if x.Versions == 0 {
		return &values, nil
	}
	var state, file string
	var reason, receipt *string
	var sent *day.Date
	if err := q.QueryRow(ctx, `SELECT state, name, reason, sent_on, receipt FROM authority.version WHERE report_id = $1 ORDER BY number DESC LIMIT 1`, id).Scan(&state, &file, &reason, &sent, &receipt); err != nil {
		return nil, err
	}
	values["file"], values["file state"] = file, state
	if reason != nil {
		values["reason"] = *reason
	}
	if receipt != nil {
		values["receipt"], values["sent_on"] = *receipt, sent
	}
	return &values, nil
}

// held locks a report that somebody wants to change.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (coreapi.AuthorityReport, error) {
	if err := whole(ctx); err != nil {
		return coreapi.AuthorityReport{}, err
	}
	list, err := reportList(ctx, tx, `WHERE x.id = $1 FOR UPDATE OF x`, id)
	switch {
	case err != nil:
		return coreapi.AuthorityReport{}, err
	case len(list) == 0:
		return coreapi.AuthorityReport{}, record.NotFound
	case list[0].Version != version:
		return coreapi.AuthorityReport{}, record.Changed
	}
	return list[0], nil
}

func saveReport(ctx context.Context, tx pgx.Tx, c change.Record, x coreapi.AuthorityReport, state coreapi.AuthorityReportState, write func() error) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: ReportRecord, ID: x.Id}, x.Version, nil, func() (*map[string]any, error) { return reportLine(ctx, tx, x.Id) }, func() error {
		if err := write(); err != nil {
			return err
		}
		return record.Write(ctx, tx, x.Version, "", `UPDATE authority.report SET state = $2, change_id = $3, version = version + 1 WHERE id = $1 AND version = $4`, x.Id, state, c.ID)
	})
}

// Keep writes down a file as it was made. A draft before it is replaced.
func Keep(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.AuthorityReportInput, f File) (int, error) {
	x, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if in.Reason != nil && strings.TrimSpace(*in.Reason) == "" {
		in.Reason = nil
	}
	if err := record.Texts(map[string]*string{"reason": in.Reason}); err != nil {
		return 0, err
	}
	if in.Reason == nil && x.State == coreapi.DueSent {
		return 0, httpapi.Wrong("reason", "field_missing", "the authority has a version already; say why you correct it")
	}
	sealed, err := k.SealFile(filePlace, id.String(), f.content)
	if err != nil {
		return 0, err
	}
	return saveReport(ctx, tx, c, x, x.State, func() error {
		if _, err := tx.Exec(ctx, `UPDATE authority.version SET state = 'replaced' WHERE report_id = $1 AND state = 'draft'`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO authority.version (report_id, number, reason, made_by, checks, name, sealed, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, f.number, in.Reason, c.Actor.ID, f.checks, f.name, sealed, c.ID)
		return err
	})
}

// Approve is asked by the one who made the file, and a second person says yes.
// Nobody can ask as long as a check says no.
func Approve(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, number int, in coreapi.AuthorityReportApproval) (int, error) {
	x, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	var state coreapi.AuthorityVersionState
	var by uuid.UUID
	var checks []coreapi.AuthorityCheck
	err = tx.QueryRow(ctx, `SELECT state, made_by, checks FROM authority.version WHERE report_id = $1 AND number = $2`, id, number).Scan(&state, &by, &checks)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, record.NotFound
	case err != nil:
		return 0, err
	case state != coreapi.VersionDraft:
		return 0, problem("version_done", "this version was approved or replaced already")
	case by != c.Actor.ID:
		return 0, problem("not_your_version", "only the one who made this version asks for the approval; make a new one from the books")
	}
	for _, ch := range checks {
		ok := ch.Ok
		if ch.Kind == coreapi.CheckBooksClosed && ok { // somebody can open them again
			if ok, err = ledger.AllClosed(ctx, tx, x.Until); err != nil {
				return 0, err
			}
		}
		if !ok {
			return 0, problem("check_says_no", "a check of this report says no")
		}
	}
	next := coreapi.DueReady
	if x.State == coreapi.DueSent {
		next = coreapi.DueSent
	}
	return saveReport(ctx, tx, c, x, next, func() error {
		if _, err := tx.Exec(ctx, `UPDATE authority.version SET state = 'replaced' WHERE report_id = $1 AND state = 'approved'`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE authority.version SET state = 'approved', approval_id = $3 WHERE report_id = $1 AND number = $2`, id, number, c.ID)
		return err
	})
}

// KeepReceipt says that the authority has a version. Somebody sent it outside
// of this program.
func KeepReceipt(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, number int, in coreapi.CaseReceipt) (int, error) {
	if err := record.Texts(map[string]*string{"receipt": &in.Receipt}); err != nil {
		return 0, err
	}
	x, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if c.BusinessDate.Before(in.SentOn) || !x.Until.Before(in.SentOn) {
		return 0, httpapi.Wrong("sent_on", "date_wrong", "this is a day after the period, and not after today")
	}
	var state coreapi.AuthorityVersionState
	err = tx.QueryRow(ctx, `SELECT state FROM authority.version WHERE report_id = $1 AND number = $2`, id, number).Scan(&state)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, record.NotFound
	case err != nil:
		return 0, err
	case state != coreapi.VersionApproved:
		return 0, problem("not_approved", "only an approved version that was not sent yet gets a receipt")
	}
	return saveReport(ctx, tx, c, x, coreapi.DueSent, func() error {
		_, err := tx.Exec(ctx, `UPDATE authority.version SET state = 'sent', sent_on = $3, receipt = $4, sent_by = $5 WHERE report_id = $1 AND number = $2`, id, number, in.SentOn, in.Receipt, c.ID)
		return err
	})
}

// Kept gives the file of a version as it was made. The name says when nobody
// has approved it.
func Kept(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID, number int) (name string, content []byte, l audit.Line, err error) {
	if err := whole(ctx); err != nil {
		return "", nil, l, err
	}
	var sealed []byte
	var state coreapi.AuthorityVersionState
	var approval *uuid.UUID
	err = q.QueryRow(ctx, `SELECT name, state, approval_id, sealed FROM authority.version WHERE report_id = $1 AND number = $2`, id, number).Scan(&name, &state, &approval, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, l, record.NotFound
	}
	if err != nil {
		return "", nil, l, err
	}
	if approval == nil {
		name = "NOT APPROVED " + name
	}
	content, err = k.OpenFile(ctx, filePlace, id.String(), sealed)
	return name, content, audit.Line{Record: ReportRecord, ID: id, New: map[string]any{"name": name, "version": number}}, err
}

// Remind adds the reports of new periods, and tells people about those that the
// authority must have soon: some days before the last one, and every day until
// somebody writes down a receipt.
func (m Module) Remind(ctx context.Context, tx pgx.Tx, k *personal.Keys) error {
	today, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return err
	}
	list, err := forms(ctx, tx, `f WHERE active AND NOT EXISTS (SELECT FROM authority.report r WHERE r.form_id = f.id AND r.until_day >= $1) ORDER BY id`, today)
	if err != nil {
		return err
	}
	for _, f := range list {
		if err := addPeriods(ctx, tx, f, today); err != nil {
			return err
		}
	}
	// A new day begins with the clock, also when the day end of yesterday waits.
	clock, _, err := m.Clock(ctx, tx)
	if err != nil {
		return err
	}
	if clock.Before(today) {
		clock = today
	}
	rows, err := tx.Query(ctx, `
		UPDATE authority.report x SET told_on = $1 FROM authority.form f
		WHERE f.id = x.form_id AND f.active AND x.state <> 'sent' AND x.until_day < $1 AND x.due_on - f.remind_days <= $1 AND x.told_on IS DISTINCT FROM $1
		RETURNING f.name, x.until_day, x.due_on`, clock)
	if err != nil {
		return err
	}
	type news struct {
		Name       string
		Until, Due day.Date
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[news])
	if err != nil {
		return err
	}
	for _, n := range due {
		kind := soon
		if n.Due.Before(clock) {
			kind = late
		}
		if err := m.tell(ctx, tx, k, makes, kind, map[string]string{"report": n.Name + ", " + n.Until.Words(), "last_day": n.Due.Words()}); err != nil {
			return err
		}
	}
	return m.tellRatios(ctx, tx, k)
}

// Start holds samples for a new institution. Accounts are written by their code,
// ready reports by their name.
type Start struct {
	Ratios []startRatio `json:"ratios"`
	Forms  []startForm  `json:"forms"`
}

type startPart struct {
	coreapi.AuthorityPart
	Account string `json:"account"`
}

type startRatio struct {
	coreapi.RatioInput
	Top    []startPart `json:"top"`
	Bottom []startPart `json:"bottom"`
}

type startForm struct {
	coreapi.AuthorityFormInput
	Report string `json:"report"`
	Lines  []struct {
		Text  string      `json:"text"`
		Parts []startPart `json:"parts"`
	} `json:"lines"`
}

// Install adds the samples. The first period of a report is the one of today.
func Install(ctx context.Context, tx pgx.Tx, c change.Record, s Start) error {
	accounts, err := ledger.Accounts(ctx, tx)
	if err != nil {
		return err
	}
	codes := map[string]uuid.UUID{}
	for _, a := range accounts {
		codes[a.Code] = a.Id
	}
	parts := func(list []startPart) (out []coreapi.AuthorityPart) {
		for _, p := range list {
			if id, there := codes[p.Account]; there {
				p.AccountId = &id
			}
			out = append(out, p.AuthorityPart)
		}
		return out
	}
	for _, r := range s.Ratios {
		r.RatioInput.Active, r.RatioInput.Top, r.RatioInput.Bottom = true, parts(r.Top), parts(r.Bottom)
		id, err := uuid.NewV7()
		if err == nil {
			_, err = SaveRatio(ctx, tx, c, id, r.RatioInput)
		}
		if err != nil {
			return fmt.Errorf("ratio %s: %w", r.Name, err)
		}
	}
	for _, f := range s.Forms {
		in := f.AuthorityFormInput
		in.Active, in.FirstOn, in.Lines = true, c.BusinessDate, []coreapi.AuthorityLine{}
		for _, l := range f.Lines {
			in.Lines = append(in.Lines, coreapi.AuthorityLine{Text: l.Text, Parts: parts(l.Parts)})
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if f.Report != "" {
			report, err := reports.Called(ctx, tx, f.Report)
			if err != nil {
				return fmt.Errorf("report %s: %w", f.Report, err)
			}
			in.ReportId = &report
		}
		if _, err := SaveForm(ctx, tx, c, id, in); err != nil {
			return fmt.Errorf("form %s: %w", f.Name, err)
		}
	}
	return nil
}
