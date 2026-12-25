package approvals

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Replay is an approved request on its way through the same operation again.
type Replay struct {
	Request uuid.UUID
	Maker   uuid.UUID
	Origin  string
	Amount  decimal.Decimal
	Content string // method, address and body, as they came
	// Approve writes the last yes. It runs first in the transaction of the
	// change, so both are saved or none.
	Approve func(ctx context.Context, tx pgx.Tx, c change.Record) error
}

// Run sends a request through its operation and gives the answer.
type Run func(ctx context.Context, r Replay) (answer []byte, err error)

var words = map[coreapi.ApprovalAnswerInputAnswer]string{coreapi.ApprovalAnswerInputAnswerApprove: "approved", coreapi.ApprovalAnswerInputAnswerReject: "rejected", coreapi.ApprovalAnswerInputAnswerSendBack: "sent back", coreapi.ApprovalAnswerInputAnswerAgainst: "voted no", coreapi.ApprovalAnswerInputAnswerAbstain: "no opinion"}

// steps are the same words in the history of a request.
var steps = map[coreapi.ApprovalAnswerInputAnswer]string{coreapi.ApprovalAnswerInputAnswerApprove: "approved", coreapi.ApprovalAnswerInputAnswerReject: "rejected", coreapi.ApprovalAnswerInputAnswerSendBack: "sent_back", coreapi.ApprovalAnswerInputAnswerAgainst: "against", coreapi.ApprovalAnswerInputAnswerAbstain: "abstained"}

// Answer is the yes or no of a second person.
func (m *Module) Answer(ctx context.Context, i *program.Institution, id uuid.UUID, in coreapi.ApprovalAnswerInput, run Run) (coreapi.ApprovalAnswered, error) {
	out, err := m.answer(ctx, i, id, in, run)
	// The same answer sent twice at one moment: the other one was saved.
	if p, is := isProblem(err); is && (p == errOver || p == errTwice) {
		if r, known, _ := m.one(ctx, i.Pool, id); known {
			if me, notIn := access.Asks(ctx); notIn == nil {
				if same, unsure := m.answeredSame(ctx, i, r, me.ID, in.Answer); same && unsure == nil {
					return coreapi.ApprovalAnswered{State: r.State}, nil
				}
			}
		}
	}
	return out, err
}

func (m *Module) answer(ctx context.Context, i *program.Institution, id uuid.UUID, in coreapi.ApprovalAnswerInput, run Run) (coreapi.ApprovalAnswered, error) {
	var out coreapi.ApprovalAnswered
	keys, me, err := institutionKeys(ctx, i)
	if err != nil {
		return out, err
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
	}
	if in.Answer != coreapi.ApprovalAnswerInputAnswerApprove || reason != "" {
		if err := record.Texts(map[string]*string{"reason": &reason}); err != nil {
			return out, err
		}
	}
	p, err := m.person(ctx, i.Pool, keys, me.ID, &me)
	if err != nil {
		return out, err
	}
	// The checks are repeated with the request held. Two people can agree at
	// the same moment; then the second one runs the change.
	for range 3 {
		r, known, err := m.one(ctx, i.Pool, id)
		if err != nil {
			return out, err
		}
		if !known {
			return out, record.NotFound
		}
		again, err := m.answeredSame(ctx, i, r, me.ID, in.Answer)
		if err != nil {
			return out, err
		}
		if again {
			// It may have been saved after the request was read.
			r, _, err = m.one(ctx, i.Pool, id)
			out.State = r.State
			return out, err
		}
		if r.State != coreapi.ApprovalStateWaiting {
			return out, errOver
		}
		maker, err := m.access.Checker(ctx, i.Pool, keys, r.maker, nil)
		if err != nil {
			return out, err
		}
		away, complete, err := m.may(ctx, i.Pool, keys, r, p, maker)
		if err != nil {
			return out, err
		}
		v := decision{m: m, keys: keys, id: id, by: p, me: me.Actor(), maker: maker, away: away, reason: reason, answer: in.Answer}
		if in.Answer == coreapi.ApprovalAnswerInputAnswerApprove && complete && !r.Afterwards {
			content, err := keys.Open(ctx, contentPlace, r.Id.String(), r.content)
			if err != nil {
				return out, err
			}
			answer, err := run(ctx, Replay{Request: id, Maker: r.maker, Origin: r.origin, Amount: r.amount(), Content: content.Reveal(), Approve: v.approve})
			if err != nil {
				return out, err
			}
			// A code for a new password was sent after the change.
			var sent struct {
				Sent     *bool   `json:"sent"`
				TestCode *string `json:"test_code"`
			}
			if err := json.Unmarshal(answer, &sent); err != nil {
				return out, err
			}
			out.State, out.CodeSent, out.TestCode = coreapi.ApprovalStateApproved, sent.Sent, sent.TestCode
			return out, nil
		}
		changed := false
		err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			out.State, changed, err = v.write(ctx, tx)
			return err
		})
		if err != nil || !changed {
			return out, err
		}
	}
	return out, record.Changed
}

// answeredSame: the answer of the first try was lost on the way.
func (m *Module) answeredSame(ctx context.Context, i *program.Institution, r request, me uuid.UUID, a coreapi.ApprovalAnswerInputAnswer) (same bool, err error) {
	return same, i.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM approvals.step WHERE request_id = $1 AND user_id = $2 AND what = $3)`, r.Id, me, steps[a]).Scan(&same)
}

type decision struct {
	m      *Module
	keys   *personal.Keys
	id     uuid.UUID
	by     person
	me     change.Actor
	maker  access.Checker
	away   uuid.UUID
	reason string
	answer coreapi.ApprovalAnswerInputAnswer
}

func (d decision) step(ctx context.Context, tx pgx.Tx, what string) error {
	var away *uuid.UUID
	if d.away != uuid.Nil {
		away = &d.away
	}
	return step(ctx, tx, d.id, what, &d.me.ID, away, d.reason)
}

// approve is the last yes, in the transaction of the change itself.
func (d decision) approve(ctx context.Context, tx pgx.Tx, c change.Record) error {
	r, err := d.m.held(ctx, tx, d.id)
	if err != nil {
		return err
	}
	if r.State != coreapi.ApprovalStateWaiting {
		return errOver
	}
	away, complete, err := d.m.may(ctx, tx, d.keys, r, d.by, d.maker)
	if err != nil {
		return err
	}
	if !complete {
		return record.Changed // a yes from before does not count any more
	}
	d.away = away
	if err := d.step(ctx, tx, "approved"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE approvals.request SET state = 'approved', closed_at = clock_timestamp(), change_id = $2, remind_at = NULL, raise_at = NULL WHERE id = $1`, d.id, c.ID); err != nil {
		return err
	}
	return d.finish(ctx, tx, r, c, true)
}

// write saves every other answer. changed says that the request looks
// different now and must be looked at again.
func (d decision) write(ctx context.Context, tx pgx.Tx) (state coreapi.ApprovalState, changed bool, err error) {
	r, err := d.m.held(ctx, tx, d.id)
	if err != nil {
		return state, false, err
	}
	if r.State != coreapi.ApprovalStateWaiting {
		return state, false, errOver
	}
	away, complete, err := d.m.may(ctx, tx, d.keys, r, d.by, d.maker)
	if err != nil {
		return state, false, err
	}
	d.away = away
	date, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return state, false, err
	}
	c := change.Record{BusinessDate: date}
	state = coreapi.ApprovalStateWaiting
	vote := d.answer == coreapi.ApprovalAnswerInputAnswerAgainst || d.answer == coreapi.ApprovalAnswerInputAnswerAbstain
	switch {
	case vote && r.Votes == nil:
		return state, false, errNoVotes
	case d.answer == coreapi.ApprovalAnswerInputAnswerReject && r.Votes != nil:
		return state, false, errVotes
	case d.answer == coreapi.ApprovalAnswerInputAnswerAgainst && r.against+1 >= len(r.who):
		state = coreapi.ApprovalStateRejected
	case vote:
	case d.answer == coreapi.ApprovalAnswerInputAnswerReject:
		state = coreapi.ApprovalStateRejected
	case d.answer == coreapi.ApprovalAnswerInputAnswerSendBack && r.Afterwards:
		return state, false, errNotAfter
	case d.answer == coreapi.ApprovalAnswerInputAnswerSendBack:
		state = coreapi.ApprovalStateSentBack
	case complete && !r.Afterwards:
		return state, true, nil
	case complete:
		state = coreapi.ApprovalStateApproved
	}
	if err := d.step(ctx, tx, steps[d.answer]); err != nil {
		return state, false, err
	}
	if state != coreapi.ApprovalStateWaiting {
		if _, err := tx.Exec(ctx, `UPDATE approvals.request SET state = $2, closed_at = clock_timestamp(), remind_at = NULL, raise_at = NULL WHERE id = $1`, d.id, state); err != nil {
			return state, false, err
		}
	}
	return state, false, d.finish(ctx, tx, r, c, state != coreapi.ApprovalStateWaiting)
}

// finish puts the answer on the audit trail and tells the maker. over says that
// nobody else has to answer.
func (d decision) finish(ctx context.Context, tx pgx.Tx, r request, c change.Record, over bool) error {
	own, err := change.Direct(ctx, tx, answerAction, d.me, c.BusinessDate, change.ApprovalStep)
	if err != nil {
		return err
	}
	new := map[string]any{"number": r.Number, "answer": words[d.answer], "action": r.name}
	if d.reason != "" {
		new["reason"] = d.reason
	}
	if d.away != uuid.Nil {
		names, err := access.Names(ctx, tx, []uuid.UUID{d.away})
		if err != nil {
			return err
		}
		new["for"] = names[d.away]
	}
	// The right to check was looked at above, for every office.
	if err := audit.Changed(reach.Without(ctx), tx, own, audit.Line{Record: "approvals.request", ID: r.Id, Office: place(r.main), New: new}); err != nil {
		return err
	}
	if r.Afterwards && over && d.m.Answered != nil {
		var done uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT change_id FROM approvals.request WHERE id = $1`, r.Id).Scan(&done); err != nil {
			return err
		}
		if err := d.m.Answered(ctx, tx, own, done, d.answer == coreapi.ApprovalAnswerInputAnswerApprove); err != nil {
			return err
		}
	}
	if err := tellPages(ctx, tx, []uuid.UUID{r.maker}); err != nil {
		return err
	}
	// Money moves thousands of times a day. There the page of the maker says it.
	if k, _ := d.m.catalogue.Find(r.name); !over || k.Kind == action.Money && d.answer == coreapi.ApprovalAnswerInputAnswerApprove {
		return nil
	}
	told := words[d.answer]
	if d.answer == coreapi.ApprovalAnswerInputAnswerAgainst {
		told = words[coreapi.ApprovalAnswerInputAnswerReject]
	}
	return d.m.access.TellUsers(ctx, tx, d.keys, []uuid.UUID{r.maker}, answered,
		map[string]string{"number": numberText(r), "action": r.ActionText, "answer": told})
}

// TakeBack ends the own request.
func (m *Module) TakeBack(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	r, err := m.held(ctx, tx, id)
	if err != nil {
		return err
	}
	if r.maker != c.Actor.ID {
		return errMaker
	}
	if r.Afterwards || r.State != coreapi.ApprovalStateWaiting && r.State != coreapi.ApprovalStateSentBack {
		return errOver
	}
	if _, err := tx.Exec(ctx, `UPDATE approvals.request SET state = 'taken_back', closed_at = clock_timestamp(), remind_at = NULL, raise_at = NULL WHERE id = $1`, id); err != nil {
		return err
	}
	if err := step(ctx, tx, id, "taken_back", &c.Actor.ID, nil, ""); err != nil {
		return err
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: "approvals.request", ID: id, Office: place(r.main),
		New: map[string]any{"number": r.Number, "answer": "taken back", "action": r.name}}); err != nil {
		return err
	}
	checkers, err := m.access.WhoChecks(ctx, tx, r.name, r.offices, r.whole, r.amount(), r.maker)
	if err != nil {
		return err
	}
	return tellPages(ctx, tx, checkers)
}

func numberText(r request) string { return strconv.FormatInt(r.Number, 10) }
