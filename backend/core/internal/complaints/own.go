package complaints

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

// Says is how a client complains in the app.
const Says action.Name = "complaints.own.say"

var errNobody = problem("nobody_answers", "nobody can answer complaints now; call the branch")

// Said takes a complaint that a client wrote in the app. It goes to who is
// nearest to the branch and may answer.
func (m *Module) Said(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, about coreapi.ComplaintAbout, said string, call bool) (Own, error) {
	client, err := clients.Open(ctx, tx, c.Actor.ID)
	if err != nil {
		return Own{}, err
	}
	people, err := People(ctx, tx, client.Office, nil)
	if err != nil {
		return Own{}, err
	}
	if len(people) == 0 {
		return Own{}, errNobody
	}
	owner := people[0]
	if about == coreapi.ComplaintPerson { // not to somebody who sits beside that person
		owner = people[len(people)-1]
	}
	in := coreapi.ComplaintInput{ClientId: c.Actor.ID, Came: coreapi.CameByApp, About: about, Said: said, Way: coreapi.AnswerBySms, OwnerId: owner.Id, Files: []uuid.UUID{}}
	if call {
		in.Way = coreapi.AnswerByPhone
	}
	if about == coreapi.ComplaintPerson { // the client knows no list of the staff, so the words say who it is
		in.About, in.Said = coreapi.ComplaintOther, aboutStaff+said
	}
	if len(in.Said) > 4*limit {
		return Own{}, httpapi.Wrong("said", "field_long", "this text is too long")
	}
	if _, err := m.Take(ctx, tx, k, c, id, in); err != nil {
		return Own{}, err
	}
	list, err := OfClient(ctx, tx, c.Actor.ID)
	if err != nil {
		return Own{}, err
	}
	return list[0], nil
}

const (
	limit      = 1000
	aboutStaff = "About a member of staff: "
)

// Own is a complaint as the client sees it.
type Own struct {
	ID         uuid.UUID
	number     int64
	About      coreapi.ComplaintAbout
	Said       string
	TakenAt    time.Time
	DueOn      day.Date
	State      coreapi.ComplaintState
	Answer     *string
	AnsweredOn *day.Date
	back       *decimal.Decimal
	currency   *string
}

func (o Own) Number() string { return text(o.number) }

func (o Own) MoneyBack() *string {
	if o.back == nil {
		return nil
	}
	sum := *o.currency + " " + o.back.StringFixed(2)
	return &sum
}

// OfClient gives the last complaints of a client, the newest first, without
// what staff wrote for themselves.
func OfClient(ctx context.Context, q database.Querier, client uuid.UUID) ([]Own, error) {
	rows, err := q.Query(ctx, `SELECT id, number, about, said, taken_at, due_on, state, answer, answered_on, money_back::numeric, currency FROM complaints.complaint WHERE client_id = $1 ORDER BY id DESC LIMIT 50`, client)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o Own, err error) {
		err = r.Scan(&o.ID, &o.number, &o.About, &o.Said, &o.TakenAt, &o.DueOn, &o.State, &o.Answer, &o.AnsweredOn, &o.back, &o.currency)
		if said, person := strings.CutPrefix(o.Said, aboutStaff); person {
			o.About, o.Said = coreapi.ComplaintPerson, said
		}
		return o, err
	})
}
