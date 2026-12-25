// Package complaints keeps what clients complain about, who answers it and
// until when. Nobody answers, checks or sees a complaint about themselves.
package complaints

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Record is the name of a complaint in the audit trail.
const Record = "complaints.complaint"

const ruleRecord = "complaints.rule"

// answers is the action of those who can own a complaint.
const answers action.Name = "complaints.complaint.answer"

const (
	taken    = "complaints.taken"
	answered = "complaints.answered"
	yours    = "complaints.yours"
	late     = "complaints.late"
)

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "organisation.office.view"}
	return []action.Definition{
		{Name: "complaints.complaint.view", Kind: action.View, Text: "See complaints of clients", Needs: see},
		{Name: "complaints.complaint.take", Kind: action.Change, Check: action.Afterwards, Text: "Write down a complaint of a client", Needs: append(see, "organisation.employee.view")},
		{Name: "complaints.complaint.pass", Kind: action.Change, Text: "Give a complaint to somebody else", Needs: see},
		{Name: answers, Kind: action.Money, Text: "Answer a complaint, and give money back if it is right", Needs: append(see, "accounts.account.view")},
		{Name: "complaints.rule.view", Kind: action.View, Text: "See in how many days a complaint is answered"},
		{Name: "complaints.rule.save", Kind: action.Change, Text: "Set in how many days a complaint is answered"},
	}
}

func Messages() []messages.Kind {
	number := messages.Field{Name: "number", Text: "Number of the complaint", Sample: "C-2041"}
	until := messages.Field{Name: "until", Text: "Last day for the answer", Sample: "2027-01-08"}
	client := func(kind, name, title, body string, more messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Complaints", Class: inside.PaymentClass, Fields: []messages.Field{number, more}, First: []string{inside.SMS}, Title: title, Body: body}
	}
	staff := func(kind, name, title, body string, more ...messages.Field) messages.Kind {
		return messages.Kind{Kind: kind, Name: name, Group: "Complaints", Class: inside.SecurityClass, Fields: append([]messages.Field{number, until}, more...), First: []string{inside.Email}, Title: title, Body: body}
	}
	return []messages.Kind{
		client(taken, "Complaint received", "We have your complaint", "We have your complaint [number]. You get an answer until [until].", until),
		client(answered, "Complaint answered", "Answer to your complaint", "Your complaint [number]: [answer]", messages.Field{Name: "answer", Text: "The answer", Sample: "The fee was taken twice. We gave it back."}),
		staff(yours, "A complaint to answer", "Complaint [number] is yours to answer", "Please answer the complaint [number] until [until]. It is under Complaints."),
		staff(late, "A complaint is late", "Complaint [number] is late", "The complaint [number] was to be answered until [until]. [owner] has it.", messages.Field{Name: "owner", Text: "Who answers it", Sample: "Selam Bekele"}),
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errOver      = problem("complaint_over", "this complaint was answered already")
	errYourself  = problem("complaint_about_you", "this complaint is about you, so somebody else writes it down")
	errNotYours  = problem("complaint_not_yours", "only the one who has this complaint answers it; it can be passed on")
	errOwnerSelf = httpapi.Wrong("owner_id", "owner_about", "the complaint is about this person")
	errOwner     = httpapi.Wrong("owner_id", "owner_cannot", "this person has no right to answer complaints of this office")
)

type Module struct {
	Accounts *accounts.Module
	// Tell sends a message to a client who has a phone.
	Tell func(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID, kind string, values func(string) map[string]string) (bool, error)
	// Staff sends a message to users, and Those to who may do an action at
	// some offices.
	Staff func(ctx context.Context, tx pgx.Tx, k *personal.Keys, users []uuid.UUID, kind string, values map[string]string) error
	Those func(ctx context.Context, tx pgx.Tx, k *personal.Keys, name action.Name, offices []uuid.UUID, kind string, values map[string]string) error
}

// complaint is one with everything that the database keeps.
type complaint struct {
	coreapi.Complaint
	number                int64
	client, office, owner uuid.UUID
	person, account       *uuid.UUID
	said                  string
	files                 []uuid.UUID
	answer, lesson        *string
	currency              *string
	back                  *decimal.Decimal
	takenOn               day.Date
	on                    day.Date // the business date
}

func (c complaint) over() bool { return c.State == coreapi.ComplaintIsAnswered }

func text(number int64) string { return fmt.Sprintf("C-%d", number) }

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*complaint, error) {
	list, err := read(ctx, q, `WHERE c.id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// held reads a complaint that somebody wants to change.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*complaint, error) {
	x, err := one(ctx, tx, id, `FOR UPDATE OF c`)
	switch {
	case err != nil:
		return nil, err
	case x == nil:
		return nil, record.NotFound
	case x.over():
		return nil, errOver
	case x.Version != version:
		return nil, record.Changed
	}
	return x, reach.Check(ctx, x.office)
}

// Hidden gives the member of staff who must not see or check a complaint.
func Hidden(ctx context.Context, q database.Querier, id uuid.UUID) (uuid.UUID, error) {
	x, err := one(ctx, q, id, "")
	if err != nil || x == nil || x.person == nil {
		return uuid.Nil, err
	}
	return *x.person, nil
}

// line is what the audit trail keeps.
func line(ctx context.Context, q database.Querier, id uuid.UUID) (*map[string]any, error) {
	x, err := one(ctx, q, id, "")
	if err != nil || x == nil {
		return nil, err
	}
	values := map[string]any{"name": x.Number + ", " + x.Client.Name, "client": x.client, "came": x.Came, "about": x.About, "said": x.said, "way": x.Way, "owner": x.Owner.Name, "due_on": x.DueOn, "state": x.State}
	if x.Person != nil {
		values["person"] = x.Person.Name
	}
	if x.Result != nil {
		values["result"], values["answer"] = *x.Result, *x.answer
	}
	if x.lesson != nil {
		values["lesson"] = *x.lesson
	}
	if x.back != nil {
		values["money_back"] = *x.currency + " " + x.back.String()
	}
	return &values, nil
}

func note(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, what coreapi.ComplaintEventWhat, to *uuid.UUID, words *string) error {
	key, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO complaints.event (id, complaint_id, what, user_id, to_id, note, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`, key, id, what, c.Actor.ID, to, words, c.ID)
	return err
}

// mayOwn says whether a user can answer a complaint of an office about a person.
func mayOwn(ctx context.Context, q database.Querier, owner, office uuid.UUID, person *uuid.UUID) error {
	who, err := access.Employee(ctx, q, owner)
	if err != nil {
		return err
	}
	if person != nil && who == *person {
		return errOwnerSelf
	}
	users, err := access.WhoMakes(ctx, q, answers, office)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u == owner {
			return nil
		}
	}
	return errOwner
}

// Take writes down a complaint. The client hears its number at once, and so
// does the one who answers it.
func (m *Module) Take(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ComplaintInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	if !in.Came.Valid() || !in.About.Valid() || !in.Way.Valid() {
		return 0, httpapi.Wrong("about", "not_in_list", "this is not one of the choices")
	}
	if err := record.Texts(map[string]*string{"said": &in.Said}); err != nil {
		return 0, err
	}
	if in.About != coreapi.ComplaintPerson {
		in.PersonId = nil
	} else if in.PersonId == nil {
		return 0, httpapi.Wrong("person_id", "field_missing", "choose the member of staff")
	} else if found, err := organisation.EmployeesNamed(ctx, tx, []uuid.UUID{*in.PersonId}); err != nil {
		return 0, err
	} else if len(found) == 0 {
		return 0, httpapi.Wrong("person_id", "employee_unknown", "this member of staff does not exist")
	}
	self, err := access.Employee(ctx, tx, c.Actor.ID)
	if err != nil {
		return 0, err
	}
	if in.PersonId != nil && self == *in.PersonId {
		return 0, errYourself
	}
	all, err := clients.Shorts(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	client, there := all[in.ClientId]
	if !there {
		return 0, httpapi.Wrong("client_id", "client_unknown", "this client does not exist")
	}
	if err := reach.Check(ctx, client.Office); err != nil {
		return 0, err
	}
	if err := mayOwn(ctx, tx, in.OwnerId, client.Office, in.PersonId); err != nil {
		return 0, err
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return 0, err
	}
	due, err := lastDay(ctx, tx, client.Office, c.BusinessDate, rule.Days)
	if err != nil {
		return 0, err
	}
	if err := files.Attach(ctx, tx, c, "files", Record, id, in.Files); err != nil {
		return 0, err
	}
	var number int64
	version, err := record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id, Office: client.Office}, 0, map[string]error{"complaint_pkey": record.Changed},
		func() (*map[string]any, error) { return line(ctx, tx, id) }, func() error {
			if err := tx.QueryRow(ctx, `UPDATE complaints.last SET number = number + 1 RETURNING number`).Scan(&number); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO complaints.complaint (id, number, client_id, office_id, came, about, person_id, way, said, files, owner_id, taken_on, due_on, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 1)`,
				id, number, in.ClientId, client.Office, in.Came, in.About, in.PersonId, in.Way, in.Said, in.Files, in.OwnerId, c.BusinessDate, due, c.ID)
			return err
		})
	if err != nil {
		return version, err
	}
	if err := note(ctx, tx, c, id, coreapi.ComplaintTaken, &in.OwnerId, nil); err != nil {
		return version, err
	}
	values := map[string]string{"number": text(number), "until": due.String()}
	if _, err := m.Tell(ctx, tx, k, in.ClientId, taken, func(string) map[string]string { return values }); err != nil {
		return version, err
	}
	return version, m.mine(ctx, tx, k, c, in.OwnerId, values)
}

// mine tells somebody that a complaint is theirs now, but not who took it.
func (m *Module) mine(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, owner uuid.UUID, values map[string]string) error {
	if owner == c.Actor.ID {
		return nil
	}
	return m.Staff(ctx, tx, k, []uuid.UUID{owner}, yours, values)
}

// lastDay counts working days of the office, beginning on the next day.
func lastDay(ctx context.Context, q database.Querier, office uuid.UUID, from day.Date, days int) (day.Date, error) {
	calendar, err := organisation.ReadCalendar(ctx, q, office, from)
	if err != nil {
		return from, err
	}
	d := from
	for tries := 0; days > 0 && tries < 400; tries++ {
		if d = d.Add(1); calendar.Open(d) {
			days--
		}
	}
	return d, nil
}

// Pass gives a complaint to somebody else.
func (m *Module) Pass(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ComplaintPass) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	x, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if x.owner == in.OwnerId {
		return 0, httpapi.Wrong("owner_id", "same_person", "this person has the complaint already")
	}
	if err := mayOwn(ctx, tx, in.OwnerId, x.office, x.person); err != nil {
		return 0, err
	}
	version, err := m.save(ctx, tx, c, x, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE complaints.complaint SET owner_id = $2, change_id = $3, version = version + 1 WHERE id = $1 AND version = $4`, id, in.OwnerId, c.ID)
	})
	if err != nil {
		return version, err
	}
	if err := note(ctx, tx, c, id, coreapi.ComplaintPassed, &in.OwnerId, &in.Note); err != nil || c.Trial() {
		return version, err
	}
	return version, m.mine(ctx, tx, k, c, in.OwnerId, map[string]string{"number": x.Number, "until": x.DueOn.String()})
}

func (m *Module) save(ctx context.Context, tx pgx.Tx, c change.Record, x *complaint, write func() error) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: x.Id, Office: x.office}, x.Version, nil, func() (*map[string]any, error) { return line(ctx, tx, x.Id) }, write)
}

// Joined and moved clients take their complaints along.
func (m *Module) Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE complaints.complaint SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}
