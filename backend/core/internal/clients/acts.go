package clients

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// rate works out level and risk again.
func (x facts) rate(ctx context.Context, tx pgx.Tx) error {
	rules, err := Rules(ctx, tx)
	if err != nil {
		return err
	}
	risk, err := RiskRules(ctx, tx)
	if err == nil {
		x.derive(rules, risk)
	}
	return err
}

// ChangeStatus closes a client, opens one again, or ends a registration that
// waits for the compliance office.
func (m *Module) ChangeStatus(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientStatusInput) (int, error) {
	x, before, err := load(ctx, tx, r, id, in.Version)
	if err != nil {
		return 0, err
	}
	f, err := newForm(ctx, tx, k)
	if err != nil {
		return 0, err
	}
	reason, to := &in.Reason, coreapi.ClientStatus(in.Status)
	list, fits := "", false
	switch in.Status {
	case coreapi.ToClosed:
		if list, fits = "close_reason", x.status == coreapi.ClientActive; x.isBase() {
			list = "group_close_reason"
		}
	case coreapi.ToRejected:
		list, fits = "reject_reason", x.status == coreapi.ClientPending
	case coreapi.ToWithdrawn:
		list, fits = "withdraw_reason", x.status == coreapi.ClientPending
	case coreapi.ToActive:
		fits = !x.open() && x.status != coreapi.ClientDeceased
	}
	if !fits {
		return 0, problem("status_wrong", "this cannot be done with a client who is "+string(x.status))
	}
	if f.choice("reason", list, &reason, nil); reason == nil {
		f.no("reason", "field_missing", "this field is empty")
	}
	if err := f.err(); err != nil {
		return 0, err
	}
	x.reason, x.closedOn = reason, &r.BusinessDate
	switch in.Status {
	case coreapi.ToClosed:
		if err := m.free(ctx, tx, id); err != nil {
			return 0, err
		}
	case coreapi.ToActive:
		if err := single(ctx, tx, x); err != nil {
			return 0, err
		}
		if to, err = x.admit(ctx, tx, r); err != nil {
			return 0, err
		}
		x.closedOn = nil
	}
	x.status = to
	if err := x.rate(ctx, tx); err != nil {
		return 0, err
	}
	if err := x.save(ctx, tx, r, k, &before); err != nil || in.Status != coreapi.ToClosed {
		return x.version, err
	}
	for _, closed := range m.Closed {
		if err := closed(ctx, tx, r, id); err != nil {
			return 0, err
		}
	}
	return x.version, nil
}

// free refuses to let a client go who still has something here.
func (m *Module) free(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var all []string
	for _, holds := range m.Holds {
		list, err := holds(ctx, tx, id)
		if err != nil {
			return err
		}
		all = append(all, list...)
	}
	if len(all) > 0 {
		return problem("client_holds", "this client cannot be closed yet: "+strings.Join(all, "; "))
	}
	return nil
}

var errRefused = problem("client_refused", "the compliance office did not agree to this client")

// admit compares a client with the watch lists and says how the client comes
// in: active, or waiting for the compliance office.
func (x facts) admit(ctx context.Context, tx pgx.Tx, r change.Record) (coreapi.ClientStatus, error) {
	state := watch.State{}
	if x.risk != nil { // a group has no name of a person
		var err error
		if state, err = watch.Check(ctx, tx, x.id, x.subjects(x.country.Code)); err != nil {
			return "", err
		}
	}
	switch {
	case state.Stopped:
		return "", errRefused
	case state.Open:
		return coreapi.ClientPending, nil
	}
	if x.activeOn == nil {
		x.activeOn = &r.BusinessDate
	}
	return coreapi.ClientActive, nil
}

// Settle does with a client what the compliance office decided about a name.
func Settle(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID) error {
	x, before, err := load(ctx, tx, r, id, anyVersion)
	if errors.Is(err, errMerged) {
		return nil
	}
	if err != nil {
		return err
	}
	state, err := watch.StateOf(ctx, tx, id)
	if err != nil {
		return err
	}
	x.publicOffice, x.alike, x.listed = state.PublicOffice, state.Alike, state.Stopped
	if x.status == coreapi.ClientPending {
		switch {
		case state.Stopped:
			x.status, x.closedOn, x.reason = coreapi.ClientRejected, &r.BusinessDate, ptr(byCompliance)
		case !state.Open:
			x.status, x.activeOn = coreapi.ClientActive, &r.BusinessDate
		}
	}
	if err := x.rate(ctx, tx); err != nil {
		return err
	}
	if x.status == before.status && x.publicOffice == before.publicOffice && x.alike == before.alike && x.listed == before.listed && !before.differs(*x.client) {
		return nil
	}
	return x.save(ctx, tx, r, k, &before)
}

// Assign says who looks after a client.
func (m *Module) Assign(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientStaffInput) (int, error) {
	x, before, err := load(ctx, tx, r, id, in.Version)
	if err != nil {
		return 0, err
	}
	if !x.open() {
		return 0, errOver
	}
	if value(in.StaffId) == value(x.staff) {
		return 0, httpapi.Wrong("staff_id", "same", "nothing would change")
	}
	if in.StaffId != nil {
		if err := organisation.OfficerFor(ctx, tx, "staff_id", *in.StaffId, x.office); err != nil {
			return 0, err
		}
	}
	along, err := m.Together(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	return before.version + 1, m.assignAll(ctx, tx, k, r, append(along, id), before.staff, in.StaffId, "")
}

// Move gives a client to another office. The manager there agrees.
func (m *Module) Move(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientMove) (int, error) {
	x, before, err := load(ctx, tx, r, id, in.Version)
	if err != nil {
		return 0, err
	}
	if !x.open() {
		return 0, errOver
	}
	if in.OfficeId == x.office {
		return 0, httpapi.Wrong("office_id", "same", "nothing would change")
	}
	f, err := newForm(ctx, tx, k)
	if err != nil {
		return 0, err
	}
	f.must("reason", &in.Reason)
	if x.country, _, err = f.office(ctx, tx, "office_id", in.OfficeId); err != nil {
		return 0, err
	}
	if in.StaffId != nil && len(f.wrong) == 0 {
		if err := f.note(organisation.OfficerFor(ctx, tx, "staff_id", *in.StaffId, in.OfficeId)); err != nil {
			return 0, err
		}
	}
	if err := f.err(); err != nil {
		return 0, err
	}
	r.AskedOf(in.OfficeId)
	err = m.move(ctx, tx, k, r, x, &before, f, Way{From: x.office, To: in.OfficeId, Staff: in.StaffId, Reason: in.Reason}, true)
	return x.version, err
}

func (m *Module) move(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, x facts, before *client, f form, w Way, alone bool) error {
	for _, stays := range m.Stays {
		if err := stays(ctx, tx, x.id, alone); err != nil {
			return err
		}
	}
	x.office, x.staff = w.To, w.Staff
	x.derive(f.rules, f.risk)
	x.more = map[string]any{"reason of the move": w.Reason}
	if err := x.save(ctx, tx, r, k, before); err != nil {
		return err
	}
	if err := errors.Join(period(ctx, tx, r, x.id, coreapi.PeriodOffice, &x.office), period(ctx, tx, r, x.id, coreapi.PeriodStaff, x.staff), watch.Moved(ctx, tx, x.id, x.office)); err != nil {
		return err
	}
	for _, moved := range m.Moved {
		if err := moved(ctx, tx, k, r, x.id, w); err != nil {
			return err
		}
	}
	return nil
}

// Merge joins a double record with the one that stays. Everything that
// belongs to it goes there, and its number leads there.
func (m *Module) Merge(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientMerge) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	if in.Into == id {
		return 0, httpapi.Wrong("into", "same", "choose another record")
	}
	// Both in one order, so that two who join them the other way round do not
	// wait for each other.
	if _, err := tx.Exec(ctx, `SELECT FROM clients.client WHERE id = ANY($1) ORDER BY id FOR UPDATE`, []uuid.UUID{id, in.Into}); err != nil {
		return 0, err
	}
	from, gone, err := load(ctx, tx, r, id, in.Version)
	if err != nil {
		return 0, err
	}
	into, before, err := load(ctx, tx, r, in.Into, anyVersion)
	if errors.Is(err, record.NotFound) || errors.Is(err, errMerged) {
		return 0, httpapi.Wrong("into", "not_found", "this client does not exist")
	}
	if err != nil {
		return 0, err
	}
	if from.kind != into.kind || from.risk == nil {
		return 0, httpapi.Wrong("into", "other_kind", "only two persons or two companies can be joined")
	}
	if !into.open() {
		return 0, httpapi.Wrong("into", "client_over", "the record that stays must be in use")
	}
	for n := range from.papers {
		p := &from.papers[n]
		if p.old || !slices.ContainsFunc(into.papers, func(o paper) bool {
			return !o.old && o.kind == p.kind && (alone(p.kind) || p.numberSearch != nil && slices.Equal(o.numberSearch, p.numberSearch))
		}) {
			continue
		}
		replaced := *p
		p.old = true
		if err := p.save(ctx, tx, r, k, from.client, &replaced); err != nil {
			return 0, err
		}
	}
	for _, sql := range []string{`UPDATE clients.paper SET client_id = $2 WHERE client_id = $1`, `UPDATE clients.note SET client_id = $2 WHERE client_id = $1`} {
		if _, err := tx.Exec(ctx, sql, id, in.Into); err != nil {
			return 0, err
		}
	}
	if err := errors.Join(files.Move(ctx, tx, Record, id, in.Into), watch.Joined(ctx, tx, r, id, in.Into, into.office),
		period(ctx, tx, r, id, coreapi.PeriodOffice, nil), period(ctx, tx, r, id, coreapi.PeriodStaff, nil)); err != nil {
		return 0, err
	}
	for _, joined := range m.Joined {
		if err := joined(ctx, tx, r, id, in.Into); err != nil {
			return 0, err
		}
	}
	from.status, from.mergedInto, from.closedOn, from.staff, from.reason = coreapi.ClientMerged, &in.Into, &r.BusinessDate, nil, &in.Reason
	if err := from.save(ctx, tx, r, k, &gone); err != nil {
		return 0, err
	}
	into.papers = append(into.papers, from.papers...)
	state, err := watch.StateOf(ctx, tx, in.Into)
	if err != nil {
		return 0, err
	}
	into.publicOffice, into.alike, into.listed = state.PublicOffice, state.Alike, state.Stopped
	if err := into.rate(ctx, tx); err != nil {
		return 0, err
	}
	into.more = map[string]any{"took over": from.name + ", " + from.number}
	if err := into.save(ctx, tx, r, k, &before); err != nil {
		return 0, err
	}
	return from.version, nil
}

// Look records that somebody checked the data and papers of a client again.
func Look(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientLook) (int, error) {
	x, before, err := load(ctx, tx, r, id, in.Version)
	if err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	if x.status != coreapi.ClientActive || x.risk == nil {
		return 0, problem("status_wrong", "only the data of an active person or company are checked again")
	}
	for _, p := range x.papers {
		if !p.old && p.kind == coreapi.PaperIdentity && p.over(x.today) {
			return 0, problem("paper_over", "the paper "+p.what()+" has ended; add the new one first")
		}
	}
	x.lookedOn = &r.BusinessDate
	if err := x.rate(ctx, tx); err != nil {
		return 0, err
	}
	x.more = map[string]any{"note of the check": in.Note}
	err = x.save(ctx, tx, r, k, &before)
	return x.version, err
}

// SetRisk sets the risk level by hand, or lets the rules decide again.
func SetRisk(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.ClientRiskInput) (int, error) {
	x, before, err := load(ctx, tx, r, id, in.Version)
	if err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	if !x.open() {
		return 0, errOver
	}
	if x.risk == nil {
		return 0, record.NotFound
	}
	if x.listed {
		return 0, errRefused
	}
	if x.riskByHand = nil; in.Risk != nil {
		x.client.risk, x.riskByHand = in.Risk, &in.Reason
	} else {
		x.more = map[string]any{"risk by the rules again": in.Reason}
	}
	if err := x.rate(ctx, tx); err != nil {
		return 0, err
	}
	err = x.save(ctx, tx, r, k, &before)
	return x.version, err
}

// AddNote keeps a note about a client. Nobody can change it later.
func AddNote(ctx context.Context, tx pgx.Tx, r change.Record, id uuid.UUID, text string) error {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	flat := strings.ReplaceAll(text, "\n", " ")
	if err := record.Texts(map[string]*string{"text": &flat}); err != nil {
		return err
	}
	c, err := one(ctx, tx, id)
	switch {
	case err != nil:
		return err
	case c == nil:
		return record.NotFound
	case c.status == coreapi.ClientMerged:
		return errMerged
	}
	if _, err := tx.Exec(ctx, `INSERT INTO clients.note (client_id, text, user_id, change_id) VALUES ($1, $2, $3, $4)`, id, text, r.Actor.ID, r.ID); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, r, audit.Line{Record: "clients.note", ID: id, Office: c.office, New: map[string]any{"name": c.name, "note": text}})
}

// Since says from which day on somebody is a client.
func Since(ctx context.Context, q database.Querier, id uuid.UUID) (since *day.Date, err error) {
	err = q.QueryRow(ctx, `SELECT active_on FROM clients.client WHERE id = $1`, id).Scan(&since)
	if errors.Is(err, pgx.ErrNoRows) {
		err = record.NotFound
	}
	return since, err
}

// Place gives the office of a client whom the user may see.
func Place(ctx context.Context, q database.Querier, id uuid.UUID) (office uuid.UUID, err error) {
	err = q.QueryRow(ctx, `SELECT office_id FROM clients.client WHERE id = $1`, id).Scan(&office)
	if errors.Is(err, pgx.ErrNoRows) {
		return office, record.NotFound
	}
	if err != nil {
		return office, err
	}
	return office, reach.Check(ctx, office)
}
