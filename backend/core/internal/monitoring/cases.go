package monitoring

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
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
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type inquiry struct {
	coreapi.Case
	number          int64
	client, office  uuid.UUID
	owner, reported *uuid.UUID
	reason          string
	report, receipt *string
	sentOn          *day.Date
}

func inquiries(ctx context.Context, q database.Querier, rest string, args ...any) ([]inquiry, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT x.id, x.number, x.client_id, x.office_id, x.reason, x.owner_id, x.opened_on, x.due_on, x.state, x.choice, x.report, x.decided_by, x.sent_on, x.receipt,
			(SELECT count(*) FROM monitoring.alert a WHERE a.inquiry_id = x.id), x.version
		FROM monitoring.inquiry x `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (i inquiry, err error) {
		return i, r.Scan(&i.Id, &i.number, &i.client, &i.office, &i.reason, &i.owner, &i.OpenedOn, &i.DueOn, &i.State, &i.Choice, &i.report, &i.reported, &i.sentOn, &i.receipt, &i.Alerts, &i.Version)
	})
	if err != nil {
		return nil, err
	}
	var who, offices, users []uuid.UUID
	for _, i := range list {
		who, offices = append(who, i.client), append(offices, i.office)
		if i.owner != nil {
			users = append(users, *i.owner)
		}
	}
	names, places, people, err := namesOf(ctx, q, who, offices, users)
	for n := range list {
		i := &list[n]
		i.Number, i.Client, i.Office, i.Owner = caseNumber(i.number), named(names, i.client), named(places, i.office), owner(people, i.owner)
		i.Late = i.State != coreapi.CaseClosed && i.DueOn.Before(today)
	}
	return list, err
}

func caseLine(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	list, err := inquiries(ctx, q, `WHERE x.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	i := list[0]
	values := map[string]any{"name": i.Number + ", " + i.Client.Name, "client": i.client, "opened because": i.reason, "opened_on": i.OpenedOn, "due_on": i.DueOn, "state": i.State}
	if i.Owner != nil {
		values["owner"] = i.Owner.Name
	}
	if i.Choice != nil {
		values["choice"] = *i.Choice
	}
	if i.report != nil {
		values["report"] = *i.report
	}
	if i.receipt != nil {
		values["receipt"], values["sent_on"] = *i.receipt, i.sentOn
	}
	return &values, nil
}

// happened writes a line into the history of a case.
func happened(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, what coreapi.CaseEventWhat, to *uuid.UUID, choice *coreapi.CaseChoice, note *string, papers []uuid.UUID) error {
	if papers == nil {
		papers = []uuid.UUID{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO monitoring.event (inquiry_id, what, user_id, to_id, choice, note, files, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, what, c.Actor.ID, to, choice, note, papers, c.ID)
	return err
}

// open makes a case. It belongs to the one who opens it, if that person can
// also decide it.
func open(ctx context.Context, tx pgx.Tx, c change.Record, id, client, office uuid.UUID, reason string) error {
	if err := record.NewID(id, 0); err != nil {
		return err
	}
	days, err := Days(ctx, tx)
	if err != nil {
		return err
	}
	due, err := organisation.After(ctx, tx, office, c.BusinessDate, days.Cases)
	if err != nil {
		return err
	}
	has := &c.Actor.ID
	if err := mayOwn(ctx, tx, decidesCases, c.Actor.ID, office); errors.Is(err, errOwner) {
		has = nil
	} else if err != nil {
		return err
	}
	var number int64
	if err := tx.QueryRow(ctx, `UPDATE monitoring.last SET number = number + 1 RETURNING number`).Scan(&number); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO monitoring.inquiry (id, number, client_id, office_id, reason, owner_id, opened_on, due_on, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1)`,
		id, number, client, office, reason, has, c.BusinessDate, due, c.ID); err != nil {
		return err
	}
	return happened(ctx, tx, c, id, coreapi.CaseWasOpened, nil, nil, &reason, nil)
}

// into puts an alert into a case, and opens the case when there is none with
// this number.
func into(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, a alert, reason string) (opened bool, err error) {
	var client uuid.UUID
	var state coreapi.CaseState
	err = tx.QueryRow(ctx, `SELECT client_id, state FROM monitoring.inquiry WHERE id = $1 FOR UPDATE`, id).Scan(&client, &state)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		opened, err = true, open(ctx, tx, c, id, a.client, a.office, reason)
	case err != nil:
	case client != a.client:
		return false, httpapi.Wrong("case_id", "case_of_other", "this case is about another client")
	case state != coreapi.CaseOpen:
		return false, errClosed
	}
	if err != nil {
		return false, err
	}
	return opened, happened(ctx, tx, c, id, coreapi.CaseGotAlert, nil, nil, &a.Number, nil)
}

// Open begins a case without an alert.
func (m *Module) Open(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CaseInput) (int, error) {
	if err := lines(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	found, err := clients.Shorts(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	client, there := found[in.ClientId]
	if !there || reach.Check(ctx, client.Office) != nil {
		return 0, httpapi.Wrong("client_id", "client_unknown", "this client does not exist")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: CaseRecord, ID: id, Office: client.Office}, 0, map[string]error{"inquiry_pkey": record.Changed},
		func() (*map[string]any, error) { return caseLine(ctx, tx, id) }, func() error { return open(ctx, tx, c, id, in.ClientId, client.Office, in.Reason) })
}

// Cases gives the cases: open ones by their last day, those that are over with
// the newest first.
func Cases(ctx context.Context, q database.Querier, p coreapi.ListCasesParams) (out coreapi.CaseList, err error) {
	out.Items = []coreapi.Case{}
	w := choose(ctx)
	order, next := ` ORDER BY x.due_on, x.id`, `(x.due_on, x.id) > (SELECT due_on, id FROM monitoring.inquiry WHERE id = ?)`
	switch value(p.List) {
	case coreapi.CasesReported, coreapi.CasesClosed:
		w.sql += ` AND x.state = 'closed'`
		if *p.List == coreapi.CasesReported {
			w.sql += ` AND x.sent_on IS NOT NULL`
		}
		order, next = ` ORDER BY x.number DESC`, `x.number < (SELECT number FROM monitoring.inquiry WHERE id = ?)`
	case coreapi.CasesMine:
		me, err := access.Asks(ctx)
		if err != nil {
			return out, err
		}
		w.and(`x.state <> 'closed' AND x.owner_id = ?`, me.ID)
	case coreapi.CasesLate:
		today, err := organisation.BusinessDate(ctx, q)
		if err != nil {
			return out, err
		}
		w.and(`x.state <> 'closed' AND x.due_on < ?`, today)
	default:
		w.sql += ` AND x.state <> 'closed'`
	}
	if err := w.about(ctx, q, "K", p.Client, p.Office, p.Search); err != nil {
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
	list, err := inquiries(ctx, q, w.sql+order+fmt.Sprintf(` LIMIT %d`, limit+1), w.args...)
	if err != nil {
		return out, err
	}
	list, out.Next = page(list, limit, func(i inquiry) uuid.UUID { return i.Id })
	for _, i := range list {
		out.Items = append(out.Items, i.Case)
	}
	return out, nil
}

func seenCase(ctx context.Context, q database.Querier, id uuid.UUID) (inquiry, error) {
	w := choose(ctx)
	w.and(`x.id = ?`, id)
	list, err := inquiries(ctx, q, w.sql, w.args...)
	if err != nil {
		return inquiry{}, err
	}
	if len(list) == 0 {
		return inquiry{}, record.NotFound
	}
	return list[0], nil
}

// Case gives a case with all that was found out.
func (m *Module) Case(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.CaseFull, err error) {
	i, err := seenCase(ctx, q, id)
	if err != nil {
		return out, err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	who, err := clients.Shorts(ctx, q, []uuid.UUID{i.client})
	if err != nil {
		return out, err
	}
	out = coreapi.CaseFull{Case: i.Case, ClientNumber: who[i.client].Number, Reason: i.reason, Alerts: []coreapi.Alert{}, Files: []coreapi.File{}, Report: i.report, SentOn: i.sentOn, Receipt: i.receipt,
		History: []coreapi.CaseEvent{}, MayDecide: i.State != coreapi.CaseClosed && i.owner != nil && *i.owner == me.ID}
	if i.reported != nil {
		made, err := m.Made(ctx, q, []uuid.UUID{*i.reported})
		if err != nil {
			return out, err
		}
		x := made[*i.reported]
		out.MadeBy = &x.AskedBy
		if len(x.ApprovedBy) > 0 {
			out.ApprovedBy = &x.ApprovedBy[len(x.ApprovedBy)-1]
		}
	}
	list, err := alerts(ctx, q, `WHERE x.inquiry_id = $1 ORDER BY x.id`, id)
	if err != nil {
		return out, err
	}
	for _, a := range list {
		out.Alerts = append(out.Alerts, a.Alert)
	}
	rows, err := q.Query(ctx, `SELECT what, at, user_id, to_id, choice, note, files FROM monitoring.event WHERE inquiry_id = $1 ORDER BY id DESC`, id)
	if err != nil {
		return out, err
	}
	type event struct {
		coreapi.CaseEvent
		by uuid.UUID
		to *uuid.UUID
	}
	events, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (e event, err error) {
		return e, r.Scan(&e.What, &e.At, &e.by, &e.to, &e.Choice, &e.Note, &e.Files)
	})
	if err != nil {
		return out, err
	}
	var users, papers []uuid.UUID
	for _, e := range events {
		users, papers = append(users, e.by), append(papers, e.Files...)
		if e.to != nil {
			users = append(users, *e.to)
		}
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	for _, e := range events {
		if e.By = names[e.by]; e.to != nil {
			to := names[*e.to]
			e.To = &to
		}
		out.History = append(out.History, e.CaseEvent)
	}
	facts, err := files.Facts(ctx, q, papers)
	for _, f := range papers {
		out.Files = append(out.Files, facts[f])
	}
	return out, err
}

// HasFile says whether a paper belongs to a case that this person sees.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (bool, error) {
	if _, err := seenCase(ctx, q, id); err != nil {
		return false, err
	}
	return files.Belongs(ctx, q, CaseRecord, id, file)
}

// heldCase locks a case that is not over.
func heldCase(ctx context.Context, tx pgx.Tx, id uuid.UUID) (inquiry, error) {
	list, err := inquiries(ctx, tx, `WHERE x.id = $1 FOR UPDATE OF x`, id)
	switch {
	case err != nil:
		return inquiry{}, err
	case len(list) == 0 || reach.Check(ctx, list[0].office) != nil:
		return inquiry{}, record.NotFound
	case list[0].State == coreapi.CaseClosed:
		return inquiry{}, errClosed
	}
	return list[0], nil
}

func (i inquiry) save(ctx context.Context, tx pgx.Tx, c change.Record, version int, write func() error) (int, error) {
	if i.Version != version {
		return 0, record.Changed
	}
	return record.Save(ctx, tx, c, audit.Line{Record: CaseRecord, ID: i.Id, Office: i.office}, i.Version, nil, func() (*map[string]any, error) { return caseLine(ctx, tx, i.Id) }, write)
}

// AddNote adds a note or papers. It changes nothing that was there.
func (m *Module) AddNote(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CaseNote) (int, error) {
	if err := lines(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	i, err := heldCase(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if err := files.Attach(ctx, tx, c, "files", CaseRecord, id, in.Files); err != nil {
		return 0, err
	}
	if err := happened(ctx, tx, c, id, coreapi.CaseGotNote, nil, nil, &in.Note, in.Files); err != nil {
		return 0, err
	}
	return i.Version, audit.Changed(ctx, tx, c, audit.Line{Record: CaseRecord, ID: id, Office: i.office, New: map[string]any{"name": i.Number + ", " + i.Client.Name, "note": in.Note, "files": in.Files}})
}

// PassCase gives a case to somebody else.
func (m *Module) PassCase(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.MonitoringPass) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	i, err := heldCase(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if i.owner != nil && *i.owner == in.OwnerId {
		return 0, httpapi.Wrong("owner_id", "same_person", "this person has it already")
	}
	if err := mayOwn(ctx, tx, decidesCases, in.OwnerId, i.office); err != nil {
		return 0, err
	}
	version, err := i.save(ctx, tx, c, in.Version, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.inquiry SET owner_id = $2, change_id = $3, version = version + 1 WHERE id = $1 AND version = $4`, id, in.OwnerId, c.ID)
	})
	if err != nil {
		return version, err
	}
	if err := happened(ctx, tx, c, id, coreapi.CaseWasPassed, &in.OwnerId, nil, &in.Note, nil); err != nil || c.Trial() || in.OwnerId == c.Actor.ID {
		return version, err
	}
	return version, m.Staff(ctx, tx, k, []uuid.UUID{in.OwnerId}, yours, nil)
}

// DecideCase says what happens next. A higher risk and a block are written
// down here and done on the pages of the client, where they always were, so
// that nothing there tells of this case.
func (m *Module) DecideCase(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CaseDecision) (int, error) {
	if !in.Choice.Valid() {
		return 0, httpapi.Wrong("choice", "not_in_list", "this is not one of the choices")
	}
	if err := lines(map[string]*string{"reason": &in.Reason, "report": in.Report}); err != nil {
		return 0, err
	}
	i, err := heldCase(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	reports := in.Choice == coreapi.CaseReport
	switch {
	case i.owner == nil || *i.owner != c.Actor.ID:
		return 0, errNotYours
	case i.State == coreapi.CaseReporting:
		return 0, errReporting
	case reports && in.Report == nil:
		return 0, httpapi.Wrong("report", "field_missing", "write what happened, in words for the authority")
	case !reports && in.Report != nil:
		return 0, httpapi.Wrong("report", "field_wrong", "only a report for the authority has it")
	case in.Choice == coreapi.CasePapers && in.Until == nil:
		return 0, httpapi.Wrong("until", "field_missing", "until when does the client bring the papers?")
	case in.Until != nil && in.Until.Before(c.BusinessDate):
		return 0, httpapi.Wrong("until", "date_past", "this day is over")
	}
	state, due := coreapi.CaseOpen, i.DueOn
	switch in.Choice {
	case coreapi.CaseNothing:
		state = coreapi.CaseClosed
	case coreapi.CaseReport:
		state = coreapi.CaseReporting
	default:
		if in.Until != nil {
			due = *in.Until
		}
	}
	var made *uuid.UUID
	if reports {
		made = &c.ID
	}
	version, err := i.save(ctx, tx, c, in.Version, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.inquiry SET state = $2, choice = $3, due_on = $4, report = $5, decided_by = $6, change_id = $7, version = version + 1 WHERE id = $1 AND version = $8`,
			id, state, in.Choice, due, in.Report, made, c.ID)
	})
	if err != nil {
		return version, err
	}
	return version, happened(ctx, tx, c, id, coreapi.CaseWasDecided, nil, &in.Choice, &in.Reason, nil)
}

// KeepReceipt ends a case once the authority has the report. Somebody sent it
// outside of this program.
func (m *Module) KeepReceipt(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CaseReceipt) (int, error) {
	if err := record.Texts(map[string]*string{"receipt": &in.Receipt}); err != nil {
		return 0, err
	}
	i, err := heldCase(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	switch {
	case i.State != coreapi.CaseReporting:
		return 0, problem("no_report", "there is no report about this case yet")
	case c.BusinessDate.Before(in.SentOn) || in.SentOn.Before(i.OpenedOn):
		return 0, httpapi.Wrong("sent_on", "date_wrong", "this is a day since the case was opened, and not after today")
	}
	version, err := i.save(ctx, tx, c, in.Version, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE monitoring.inquiry SET state = 'closed', sent_on = $2, receipt = $3, change_id = $4, version = version + 1 WHERE id = $1 AND version = $5`,
			id, in.SentOn, in.Receipt, c.ID)
	})
	if err != nil {
		return version, err
	}
	return version, happened(ctx, tx, c, id, coreapi.CaseGotReceipt, nil, nil, &in.Receipt, nil)
}

// lines checks texts that may have several lines.
func lines(fields map[string]*string) error {
	for field, t := range fields {
		if t == nil {
			continue
		}
		plain := strings.NewReplacer("\n", "", "\r", "", "\t", "").Replace(*t)
		if err := record.Texts(map[string]*string{field: &plain}); err != nil {
			return err
		}
	}
	return nil
}
