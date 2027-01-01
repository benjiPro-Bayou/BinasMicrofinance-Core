package clients

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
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

// Base is what a group or a center has like every client. Who belongs to it
// is kept by the module groups.
type Base struct {
	ID           uuid.UUID
	Kind         coreapi.ClientKind
	Number, Name string
	ExternalID   *string
	Office       uuid.UUID
	Staff        *uuid.UUID
	Status       coreapi.ClientStatus
	Reason       *string
	RegisteredOn day.Date
	ClosedOn     *day.Date
	Version      int
}

func (b Base) IsCenter() bool { return b.Kind == coreapi.ClientCenterKind }

func (c client) isBase() bool {
	return c.kind == coreapi.ClientGroupKind || c.kind == coreapi.ClientCenterKind
}

func (c client) base() Base {
	return Base{c.id, c.kind, c.number, c.name, c.details.ExternalID, c.office, c.staff, c.status, c.reason, c.registeredOn, c.closedOn, c.version}
}

func bases(list []client) []Base {
	out := make([]Base, len(list))
	for n, c := range list {
		out[n] = c.base()
	}
	return out
}

// GetBase reads one group or center for its page.
func GetBase(ctx context.Context, q database.Querier, id uuid.UUID) (Base, error) {
	c, err := one(ctx, q, id)
	switch {
	case err != nil:
		return Base{}, err
	case c == nil || !c.isBase():
		return Base{}, record.NotFound
	}
	return c.base(), reach.Check(ctx, c.office)
}

// Bases says which groups or centers a list has. Without a status only those
// in use.
type Bases struct {
	Kind          coreapi.ClientKind
	Below         *uuid.UUID
	Status        *coreapi.ClientStatus
	Staff, Search *string
	// Among adds a condition about the record c. arg notes a value and gives
	// its place in the question.
	Among func(arg func(any) string) string
}

func (b Bases) where(ctx context.Context, q database.Querier) (w where, err error) {
	offices, err := within(ctx, q, b.Below)
	if err != nil {
		return w, err
	}
	w.offices(offices)
	status := coreapi.ClientActive
	if b.Status != nil {
		status = *b.Status
	}
	if !b.Kind.Valid() || !status.Valid() {
		return w, httpapi.Wrong("status", "field_wrong", "there is no such status")
	}
	// They stand in the question itself, so that the small indexes count.
	w.parts = append(w.parts, `c.kind = '`+string(b.Kind)+`'`, `c.status = '`+string(status)+`'`)
	if err := w.lookedAfterBy(b.Staff); err != nil {
		return w, err
	}
	if b.Search != nil {
		found, err := numbers.Find(ctx, q, *b.Search)
		if err != nil {
			return w, err
		}
		ids := make([]uuid.UUID, len(found))
		for n, f := range found {
			ids[n] = f.Record
		}
		if len(ids) > 0 {
			w.and(`c.id = ANY(?)`, ids)
		} else {
			w.words(*b.Search)
		}
	}
	if b.Among != nil {
		if more := b.Among(w.arg); more != "" {
			w.parts = append(w.parts, more)
		}
	}
	return w, nil
}

// All gives every one, or nothing with false when there are more than most.
func (b Bases) All(ctx context.Context, q database.Querier, most int) ([]Base, bool, error) {
	w, err := b.where(ctx, q)
	if err != nil {
		return nil, false, err
	}
	list, err := read(ctx, q, w.text()+` ORDER BY c.normal, c.id LIMIT `+strconv.Itoa(most+1), w.args...)
	if err != nil || len(list) > most {
		return nil, false, err
	}
	return bases(list), true, nil
}

// Page gives the ones after a cursor and says how many there are in all.
func (b Bases) Page(ctx context.Context, q database.Querier, cursor *string, limit int) (list []Base, next *string, n int, err error) {
	name, after, err := listing.ReadCursor(cursor)
	if err != nil {
		return nil, nil, 0, err
	}
	w, err := b.where(ctx, q)
	if err != nil {
		return nil, nil, 0, err
	}
	if n, err = count(ctx, q, w.text(), w.args); err != nil {
		return nil, nil, 0, err
	}
	if after != nil {
		w.parts = append(w.parts, `(c.normal, c.id) > (`+w.arg(name)+`, `+w.arg(after)+`)`)
	}
	all, err := read(ctx, q, w.text()+` ORDER BY c.normal, c.id LIMIT `+strconv.Itoa(limit+1), w.args...)
	if len(all) > limit {
		all = all[:limit]
		next = listing.Cursor{Sort: all[limit-1].normal, ID: all[limit-1].id}.Text()
	}
	return bases(all), next, n, err
}

// SaveBase makes a group or a center, or gives it another name. It is active
// at once, because each of its members was looked at. One from an old system
// is there since RegisteredOn. more goes into the audit trail.
func SaveBase(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, in Base, more map[string]any) (Base, error) {
	if in.ExternalID != nil && *in.ExternalID == "" {
		in.ExternalID = nil
	}
	texts := map[string]*string{"name": &in.Name}
	if in.ExternalID != nil {
		text := *in.ExternalID
		in.ExternalID, texts["external_id"] = &text, &text
	}
	if err := record.Texts(texts); err != nil {
		return in, err
	}
	if in.RegisteredOn.IsZero() {
		in.RegisteredOn = r.BusinessDate
	}
	c := client{id: in.ID, kind: in.Kind, office: in.Office, staff: in.Staff, status: coreapi.ClientActive, registeredOn: in.RegisteredOn, activeOn: &in.RegisteredOn, riskReasons: []string{}}
	c.name, c.normal, c.details.ExternalID, c.more = in.Name, names.Normal(in.Name), in.ExternalID, more
	if in.Version > 0 {
		now, err := heldBase(ctx, tx, in.ID, in.Version)
		switch {
		case err != nil:
			return in, err
		case now.kind != in.Kind:
			return in, record.NotFound
		case now.office != in.Office:
			return in, httpapi.Wrong("office_id", "office_stays", "move it to another office instead")
		}
		before := now
		now.name, now.normal, now.details.ExternalID = c.name, c.normal, c.details.ExternalID
		err = now.save(ctx, tx, r, k, &before)
		return now.base(), err
	}
	if err := record.NewID(in.ID, 0); err != nil {
		return in, err
	}
	if there, err := one(ctx, tx, in.ID); err != nil {
		return in, err
	} else if there != nil {
		return in, record.Changed
	}
	f := form{}
	if _, _, err := f.office(ctx, tx, "office_id", c.office); err != nil {
		return in, err
	}
	if err := f.err(); err != nil {
		return in, err
	}
	if c.staff != nil {
		if err := organisation.OfficerFor(ctx, tx, "staff_id", *c.staff, c.office); err != nil {
			return in, err
		}
	}
	if err := c.give(ctx, tx, r); err != nil {
		return in, err
	}
	if err := c.save(ctx, tx, r, k, nil); err != nil {
		return in, err
	}
	return c.base(), errors.Join(period(ctx, tx, r, c.id, coreapi.PeriodOffice, &c.office), period(ctx, tx, r, c.id, coreapi.PeriodStaff, c.staff))
}

func heldBase(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (client, error) {
	c, err := held(ctx, tx, id, version)
	switch {
	case err != nil:
		return c, err
	case !c.isBase():
		return c, record.NotFound
	}
	if err := reach.Check(ctx, c.office); err != nil {
		return c, err
	}
	if c.status != coreapi.ClientActive {
		return c, problem("group_over", "this "+string(c.kind)+" is closed; open it again first")
	}
	return c, nil
}

// HoldBase reads an open group or center for a change and keeps others
// waiting. Without a version any one will do.
func HoldBase(ctx context.Context, tx pgx.Tx, id uuid.UUID, version *int) (Base, error) {
	want := anyVersion
	if version != nil {
		want = *version
	}
	c, err := heldBase(ctx, tx, id, want)
	return c.base(), err
}

// Touch gives a group or a center a new version, because something changed
// that the module groups keeps. was and is go into the audit trail.
func Touch(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, was, is map[string]any) (int, error) {
	c, err := heldBase(ctx, tx, id, anyVersion)
	if err != nil {
		return 0, err
	}
	before := c
	before.more, c.more = was, is
	err = c.save(ctx, tx, r, k, &before)
	return c.version, err
}

// HoldAll reads clients for a change, in one order, and keeps others waiting.
func HoldAll(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Short, error) {
	if _, err := tx.Exec(ctx, `SELECT FROM clients.client WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
		return nil, err
	}
	return Shorts(ctx, tx, ids)
}

// Periods tells who looked after a client and in which office.
func Periods(ctx context.Context, q database.Querier, id uuid.UUID) ([]coreapi.ClientPeriod, error) {
	return periods(ctx, q, id)
}

// assignAll gives clients to another member of staff. Those whom somebody else
// looks after stay as they are.
func (m *Module) assignAll(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, ids []uuid.UUID, from, to *uuid.UUID, reason string) error {
	list, err := read(ctx, tx, `WHERE c.id = ANY($1) AND c.staff_id IS NOT DISTINCT FROM $2 AND c.status IN ('pending', 'active') ORDER BY c.id FOR UPDATE`, ids, from)
	if err != nil {
		return err
	}
	for n := range list {
		c := &list[n]
		before := *c
		c.staff = to
		if reason != "" {
			c.more = map[string]any{"reason of the change": reason}
		}
		if err := errors.Join(c.save(ctx, tx, r, k, &before), period(ctx, tx, r, c.id, coreapi.PeriodStaff, to)); err != nil {
			return err
		}
		for _, assigned := range m.Assigned {
			if err := assigned(ctx, tx, k, r, c.id, from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

// MoveAll takes clients to another office together with their group.
func (m *Module) MoveAll(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, ids []uuid.UUID, w Way) error {
	f, err := newForm(ctx, tx, k)
	if err != nil {
		return err
	}
	country, _, err := f.office(ctx, tx, "office_id", w.To)
	if err := errors.Join(err, f.err()); err != nil {
		return err
	}
	for _, id := range ids {
		x, before, err := load(ctx, tx, r, id, anyVersion)
		if err != nil {
			return err
		}
		x.country = country
		if err := m.move(ctx, tx, k, r, x, &before, f, w, false); err != nil {
			return err
		}
	}
	return nil
}
