// Package surveys keeps what clients answered in a survey, and what the
// answers mean. The questions and their scores are made in the settings.
package surveys

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls it. The key there is the one of the
// client.
const Record = "surveys.survey"

func Actions() []action.Definition {
	needs := []action.Name{"clients.client.view", "surveys.survey.view"}
	return []action.Definition{
		{Name: "surveys.survey.view", Kind: action.View, Text: "See surveys and what clients answered", Needs: needs[:1]},
		{Name: "surveys.survey.take", Kind: action.Change, Text: "Ask a client the questions of a survey", Needs: needs},
		{Name: Answers, Kind: action.Guest, Text: "A client answers a survey alone"},
		{Name: "surveys.survey.cross_out", Kind: action.Change, Text: "Cross out answers that are wrong", Needs: needs},
	}
}

// All gives the surveys of today. The scores stay away, so that nobody chooses
// an answer for its score.
func All(ctx context.Context, q database.Querier) (out coreapi.SurveyList, err error) {
	out.Items = []coreapi.Survey{}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := products.Surveys(ctx, q, today)
	for _, s := range list {
		if !s.Open {
			continue
		}
		x := coreapi.Survey{Id: s.ID, Version: s.Version, Name: s.Name, Description: text(s.Description), Country: text(s.Country)}
		for _, question := range s.Questions {
			answers := make([]string, len(question.Answers))
			for n, a := range question.Answers {
				answers[n] = a.Text
			}
			x.Questions = append(x.Questions, coreapi.SurveyQuestion{Question: question.Text, Answers: answers})
		}
		out.Items = append(out.Items, x)
	}
	return out, err
}

func text(t string) *string {
	if t == "" {
		return nil
	}
	return &t
}

// taken is a survey that a client answered.
type taken struct {
	coreapi.ClientSurvey
	client, survey uuid.UUID
	of             int
	answers        []int16
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]taken, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, survey_id, survey_version, taken_on, user_id, answers, score, reading, crossed_out, version FROM surveys.taken `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (t taken, err error) {
		var by uuid.UUID
		err = r.Scan(&t.Id, &t.client, &t.survey, &t.of, &t.TakenOn, &by, &t.answers, &t.Score, &t.Reading, &t.CrossedOut, &t.Version)
		t.By = by.String()
		return t, err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, t := range list {
		ids[n] = t.survey
	}
	names, err := products.Names(ctx, q, ids)
	for n := range list {
		list[n].Name = names[list[n].survey]
	}
	return list, err
}

// List gives what a client answered, the newest first. By is the key of a
// user; the caller names the person.
func List(ctx context.Context, q database.Querier, client uuid.UUID, cursor *string, most *int) (out coreapi.ClientSurveyList, err error) {
	out.Items = []coreapi.ClientSurvey{}
	if _, err := clients.Place(ctx, q, client); err != nil {
		return out, err
	}
	_, before, err := listing.ReadCursor(cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(most)
	list, err := read(ctx, q, `WHERE client_id = $1 AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, client, before, limit+1)
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, t := range list {
		out.Items = append(out.Items, t.ClientSurvey)
	}
	return out, err
}

func one(ctx context.Context, q database.Querier, client, id uuid.UUID) (*taken, error) {
	list, err := read(ctx, q, `WHERE id = $1 AND client_id = $2`, id, client)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// said gives the questions with the answers of the client.
func (t taken) said(ctx context.Context, q database.Querier) (out coreapi.ClientSurveyFull, err error) {
	s, err := products.SurveyVersion(ctx, q, t.survey, t.of)
	if err != nil {
		return out, err
	}
	if s == nil || len(s.Questions) != len(t.answers) {
		return out, fmt.Errorf("the questions of the survey %s are not there", t.Id)
	}
	out.Survey = t.ClientSurvey
	for n, question := range s.Questions {
		a := question.Answers[t.answers[n]]
		out.Answers = append(out.Answers, coreapi.SurveyAnswer{Question: question.Text, Answer: a.Text, Score: a.Score})
	}
	return out, nil
}

// Get gives one survey with the answers.
func Get(ctx context.Context, q database.Querier, client, id uuid.UUID) (out coreapi.ClientSurveyFull, err error) {
	if _, err := clients.Place(ctx, q, client); err != nil {
		return out, err
	}
	t, err := one(ctx, q, client, id)
	if err != nil {
		return out, err
	}
	if t == nil {
		return out, record.NotFound
	}
	return t.said(ctx, q)
}

// save writes a survey with its audit line.
func save(ctx context.Context, tx pgx.Tx, r change.Record, c clients.Short, client, id uuid.UUID, version int, write func() error) (int, error) {
	return record.Save(ctx, tx, r, audit.Line{Record: Record, ID: client, Office: c.Office}, version, map[string]error{"taken_pkey": record.Changed}, func() (*map[string]any, error) {
		t, err := one(ctx, tx, client, id)
		if err != nil || t == nil {
			return nil, err
		}
		full, err := t.said(ctx, tx)
		if err != nil {
			return nil, err
		}
		values := map[string]any{"name": c.Name, "survey": t.Name, "taken_on": t.TakenOn, "score": t.Score}
		if t.Reading != nil {
			values["reading"] = *t.Reading
		}
		if t.CrossedOut != nil {
			values["crossed_out"] = *t.CrossedOut
		}
		for n, a := range full.Answers {
			values["answer_"+strconv.Itoa(n+1)] = a.Question + " " + a.Answer
		}
		return &values, nil
	}, write)
}

// Take keeps the answers of a client.
func Take(ctx context.Context, tx pgx.Tx, r change.Record, client, id uuid.UUID, in coreapi.ClientSurveyInput) (int, error) {
	c, err := clients.Open(ctx, tx, client)
	if err != nil {
		return 0, err
	}
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	list, err := products.Surveys(ctx, tx, r.BusinessDate)
	if err != nil {
		return 0, err
	}
	n := slices.IndexFunc(list, func(s products.Survey) bool { return s.ID == in.SurveyId && s.Open })
	if n < 0 {
		return 0, httpapi.Wrong("survey_id", "item_not_active", "this survey does not count today")
	}
	s := list[n]
	if s.Version != in.SurveyVersion {
		return 0, httpapi.Wrong("survey_version", "changed_meanwhile", "the questions changed; open the survey again")
	}
	if r.BusinessDate.Before(in.TakenOn) {
		return 0, httpapi.Wrong("taken_on", "date_wrong", "this day has not come yet")
	}
	if len(in.Answers) != len(s.Questions) {
		return 0, httpapi.Wrong("answers", "field_missing", "answer every question")
	}
	answers, score := make([]int16, len(in.Answers)), 0
	for n, a := range in.Answers {
		if a >= len(s.Questions[n].Answers) {
			return 0, httpapi.Wrong(fmt.Sprintf("answers.%d", n), "not_in_list", "this is not one of the answers")
		}
		answers[n], score = int16(a), score+s.Questions[n].Answers[a].Score
	}
	var twice bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM surveys.taken WHERE client_id = $1 AND survey_id = $2 AND taken_on = $3 AND crossed_out IS NULL AND id <> $4)`,
		client, s.ID, in.TakenOn, id).Scan(&twice); err != nil {
		return 0, err
	}
	if twice {
		return 0, httpapi.Wrong("taken_on", "row_twice", "this client answered the survey on this day already")
	}
	return save(ctx, tx, r, c, client, id, 0, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO surveys.taken (id, client_id, survey_id, survey_version, taken_on, user_id, answers, score, reading, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1, $10)`,
			id, client, s.ID, s.Version, in.TakenOn, r.Actor.ID, answers, score, text(s.Reading(score)), r.ID)
		return err
	})
}

// CrossOut says that answers do not count. They stay, so that everybody can
// see what was there.
func CrossOut(ctx context.Context, tx pgx.Tx, r change.Record, client, id uuid.UUID, in coreapi.ClientSurveyCrossOut) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	c, err := clients.Open(ctx, tx, client)
	if err != nil {
		return 0, err
	}
	t, err := one(ctx, tx, client, id)
	if err != nil {
		return 0, err
	}
	if t == nil {
		return 0, record.NotFound
	}
	if t.CrossedOut != nil {
		return 0, httpapi.Wrong("reason", "status_wrong", "these answers are crossed out already")
	}
	return save(ctx, tx, r, c, client, id, in.Version, func() error {
		return record.Write(ctx, tx, in.Version, "", `UPDATE surveys.taken SET crossed_out = $2, change_id = $3, version = version + 1 WHERE id = $1 AND version = $4`, id, in.Reason, r.ID)
	})
}

// Join lets the answers of a client go along when two records are joined.
func Join(c *clients.Module) {
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE surveys.taken SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}

// Asks gives the surveys that a client answers alone and did not answer yet.
func Asks(ctx context.Context, q database.Querier, client uuid.UUID) ([]coreapi.Survey, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	online, err := products.Surveys(ctx, q, today)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT survey_id FROM surveys.taken WHERE client_id = $1 AND user_id = $1 AND crossed_out IS NULL`, client)
	if err != nil {
		return nil, err
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	all, err := All(ctx, q)
	out := []coreapi.Survey{}
	for _, s := range all.Items {
		if slices.ContainsFunc(online, func(o products.Survey) bool { return o.ID == s.Id && o.Online }) && !slices.Contains(done, s.Id) {
			out = append(out, s)
		}
	}
	return out, err
}

// Answers is the action with which a client answers alone.
const Answers action.Name = "surveys.own.answer"

// Answer takes the answers of the client alone, once for each survey.
func Answer(ctx context.Context, tx pgx.Tx, r change.Record, id uuid.UUID, in coreapi.ClientSurveyInput) error {
	open, err := Asks(ctx, tx, r.Actor.ID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(open, func(s coreapi.Survey) bool { return s.Id == in.SurveyId }) {
		return httpapi.Problem{Status: 409, Code: "survey_done", Message: "this survey is answered or over"}
	}
	_, err = Take(ctx, tx, r, r.Actor.ID, id, in)
	return err
}
