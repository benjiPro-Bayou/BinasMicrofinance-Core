package access

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	trailDays    = 7  // without a choice
	trailLongest = 92 // at once
	trailExport  = 100_000
)

func (m *Module) trailFilter(ctx context.Context, i *program.Institution, me Me, p coreapi.ListAuditLinesParams) (f audit.Filter, err error) {
	if f.Secret, err = m.Secret(ctx, i.Pool); err != nil {
		return f, err
	}
	from, until := me.rules.today().Add(1-trailDays), me.rules.today()
	if p.Until != nil {
		until = *p.Until
		from = until.Add(1 - trailDays)
	}
	if p.From != nil {
		from = *p.From
	}
	if until.Before(from) {
		return f, httpapi.Wrong("until", "date_order", "the last day is before the first")
	}
	if from.Add(trailLongest).Before(until) {
		return f, httpapi.Wrong("from", "range_too_long", "choose at most 92 days")
	}
	midnight := func(d day.Date) (time.Time, error) {
		return time.ParseInLocation(time.DateOnly, d.String(), me.rules.zone)
	}
	if f.From, err = midnight(from); err != nil {
		return f, err
	}
	if f.Until, err = midnight(until.Add(1)); err != nil {
		return f, err
	}
	if p.Kind != nil {
		kind := string(*p.Kind)
		f.Kind = &kind
	}
	f.Action, f.Record, f.RecordID, f.Offices = p.Action, p.Record, p.RecordId, reach.List(ctx)
	if p.Actor != nil {
		f.Actors = []uuid.UUID{*p.Actor}
	}
	if words := listing.Words(p.Search); len(words) > 0 {
		if id, err := uuid.Parse(words[0]); err == nil {
			f.RecordID = &id
		} else {
			rows, err := i.Pool.Query(ctx, `
				SELECT array_agg(id) FROM (SELECT u.id FROM access.user_account u
					WHERE NOT EXISTS (SELECT FROM unnest($1::text[]) w WHERE position(w IN lower(u.first_name || ' ' || u.last_name || ' ' || u.username)) = 0) LIMIT 500) x`, words)
			if err != nil {
				return f, err
			}
			defer rows.Close()
			f.Actors = []uuid.UUID{}
			for rows.Next() {
				if err := rows.Scan(&f.Actors); err != nil {
					return f, err
				}
			}
			if f.Actors == nil {
				f.Actors = []uuid.UUID{}
			}
			if err := rows.Err(); err != nil {
				return f, err
			}
		}
	}
	if p.Below != nil {
		below, err := officesBelow(ctx, i.Pool, p.Below)
		if err != nil {
			return f, err
		}
		if f.Offices != nil {
			below = slices.DeleteFunc(below, func(o uuid.UUID) bool { return !slices.Contains(f.Offices, o) })
		}
		f.Offices = below
	}
	return f, nil
}

// Trail gives who did what, the newest first.
func (m *Module) Trail(ctx context.Context, i *program.Institution, p coreapi.ListAuditLinesParams) (coreapi.AuditLineList, error) {
	out := coreapi.AuditLineList{Items: []coreapi.AuditLine{}}
	me, err := Asks(ctx)
	if err != nil {
		return out, err
	}
	f, err := m.trailFilter(ctx, i, me, p)
	if err != nil {
		return out, err
	}
	if _, f.Before, err = listing.ReadCursor(p.Cursor); err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := audit.Find(ctx, i.Pool, f, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].ID}.Text()
	}
	out.Items, err = m.inWords(ctx, i, list)
	return out, err
}

// inWords adds the names of people, offices and actions.
func (m *Module) inWords(ctx context.Context, i *program.Institution, list []audit.Entry) ([]coreapi.AuditLine, error) {
	var people, offices []uuid.UUID
	for _, e := range list {
		if e.Actor.Kind == change.User && !slices.Contains(people, e.Actor.ID) {
			people = append(people, e.Actor.ID)
		}
		if e.Office != nil && !slices.Contains(offices, *e.Office) {
			offices = append(offices, *e.Office)
		}
	}
	names := map[uuid.UUID]string{}
	rows, err := i.Pool.Query(ctx, `SELECT id, first_name || ' ' || last_name FROM access.user_account WHERE id = ANY($1)`, people)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, i.Pool, offices)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.AuditLine, 0, len(list))
	for _, e := range list {
		l := coreapi.AuditLine{Id: e.ID, At: e.At, Kind: coreapi.TrailKind(e.Kind), Action: string(e.Action), ActionText: m.textOf(e.Action),
			Record: e.Record, RecordId: e.RecordID, Name: e.Name}
		switch e.Actor.Kind {
		case change.User:
			id := e.Actor.ID
			l.By, l.ById = names[id], &id
		case change.System:
			l.By = "The server"
		default:
			l.By = "Another program"
		}
		if e.Office != nil {
			l.Office = &coreapi.Named{Id: *e.Office, Name: places[*e.Office]}
		}
		out = append(out, l)
	}
	return out, nil
}

func (m *Module) TrailLine(ctx context.Context, i *program.Institution, id uuid.UUID) (coreapi.AuditLineFull, error) {
	out := coreapi.AuditLineFull{Values: []coreapi.AuditValue{}}
	e, known, err := audit.Read(ctx, i.Pool, id)
	if err != nil {
		return out, err
	}
	secret, err := m.Secret(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	if !known || e.Tells(secret) {
		return out, record.NotFound
	}
	office := uuid.Nil
	if e.Office != nil {
		office = *e.Office
	}
	if err := reach.Check(ctx, office); err != nil {
		return out, err
	}
	list, err := m.inWords(ctx, i, []audit.Entry{e})
	if err != nil {
		return out, err
	}
	out.Line, out.Reason = list[0], e.Reason
	if e.Actor.Origin != "" {
		out.Origin = &e.Actor.Origin
	}
	values, err := e.Differences()
	for _, v := range values {
		out.Values = append(out.Values, coreapi.AuditValue{Field: v.Field, Old: v.Old, New: v.New})
	}
	return out, err
}

// History gives all changes of one record, the newest first. The caller has
// checked that the user may see the record.
func (m *Module) History(ctx context.Context, i *program.Institution, id uuid.UUID, cursor *string, most *int) ([]coreapi.AuditLineFull, *string, error) {
	_, before, err := listing.ReadCursor(cursor)
	if err != nil {
		return nil, nil, err
	}
	secret, err := m.Secret(ctx, i.Pool)
	if err != nil {
		return nil, nil, err
	}
	kind, limit := "change", listing.Limit(most)
	list, err := audit.Find(ctx, i.Pool, audit.Filter{From: time.Unix(0, 0), Until: time.Now().Add(time.Hour), Kind: &kind, RecordID: &id, Before: before, Values: true, Secret: secret}, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *string
	if len(list) > limit {
		list = list[:limit]
		next = listing.Cursor{ID: list[limit-1].ID}.Text()
	}
	words, err := m.inWords(ctx, i, list)
	if err != nil {
		return nil, nil, err
	}
	out := make([]coreapi.AuditLineFull, len(list))
	for n, e := range list {
		out[n] = coreapi.AuditLineFull{Line: words[n], Values: []coreapi.AuditValue{}}
		values, err := e.Differences()
		if err != nil {
			return nil, nil, err
		}
		for _, v := range values {
			if v.Field != "version" {
				out[n].Values = append(out[n].Values, coreapi.AuditValue{Field: v.Field, Old: v.Old, New: v.New})
			}
		}
	}
	return out, next, nil
}

// ExportTrail gives the found lines as a file, and the trail keeps who took it.
func (m *Module) ExportTrail(ctx context.Context, i *program.Institution, p coreapi.ListAuditLinesParams) ([]byte, error) {
	me, err := Asks(ctx)
	if err != nil {
		return nil, err
	}
	if r, _ := reach.Of(ctx); !r.Exports {
		return nil, problem(http.StatusForbidden, "export_not_allowed", "your role may not take data out of the system")
	}
	f, err := m.trailFilter(ctx, i, me, p)
	if err != nil {
		return nil, err
	}
	list, err := audit.Find(ctx, i.Pool, f, trailExport+1)
	if err != nil {
		return nil, err
	}
	if len(list) > trailExport {
		return nil, httpapi.Wrong("from", "export_too_large", "more than 100,000 lines; choose fewer days")
	}
	words, err := m.inWords(ctx, i, list)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString("\ufeff") // so that Excel reads other alphabets right
	w := csv.NewWriter(&out)
	_ = w.Write([]string{"Number", "Time", "Kind", "User", "Action", "Record", "Name", "Record number", "Office"})
	for _, l := range words {
		row := []string{l.Id.String(), l.At.In(me.rules.zone).Format(time.RFC3339), string(l.Kind), l.By, l.ActionText, l.Record, "", "", ""}
		if l.Name != nil {
			row[6] = *l.Name
		}
		if l.RecordId != nil {
			row[7] = l.RecordId.String()
		}
		if l.Office != nil {
			row[8] = l.Office.Name
		}
		for n := range row {
			row[n] = plain(row[n])
		}
		_ = w.Write(row)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return out.Bytes(), audit.Noted(ctx, i.Pool, audit.Look, action.Name("audit.line.export"), me.actor(), audit.Line{Record: "audit.line", Office: me.Office,
		New: map[string]any{"lines": len(list), "from": f.From, "until": f.Until}})
}

// plain keeps a table program from running a text as a formula.
func plain(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}
