package access

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type review struct {
	ID         uuid.UUID
	From, Till day.Date
	Open       bool
}

func lastReview(ctx context.Context, q database.Querier) (v review, known bool, err error) {
	err = q.QueryRow(ctx, `SELECT id, starts_on, answers_until, closed_at IS NULL FROM access.review ORDER BY id DESC LIMIT 1`).
		Scan(&v.ID, &v.From, &v.Till, &v.Open)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, false, nil
	}
	return v, err == nil, err
}

const (
	// $1 today, $2 the review, $3 offices in reach.
	reviewed = ` FROM access.user_account u JOIN access.proof p ON p.user_id = u.id
		LEFT JOIN access.review_answer w ON w.review_id = $2 AND w.user_id = u.id
		WHERE ($3::uuid[] IS NULL OR u.office_id = ANY($3)) AND (w.user_id IS NOT NULL OR u.status = 'active'
			AND EXISTS (SELECT FROM access.user_role a WHERE a.user_id = u.id AND coalesce(a.ends_on, 'infinity') >= $1::date)) `
	unused = `(coalesce(p.signed_in_at, p.password_set_at, '-infinity') < clock_timestamp() - interval '60 days')`
)

func (m *Module) Review(ctx context.Context, i *program.Institution) (out coreapi.AccessReview, err error) {
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	out.EveryMonths = r.ReviewMonths
	v, known, err := lastReview(ctx, i.Pool)
	if err != nil || !known {
		return out, err
	}
	out.Open, out.StartsOn, out.AnswersUntil = v.Open, &v.From, &v.Till
	return out, i.Pool.QueryRow(ctx, `
		SELECT count(*), count(w.answer), count(*) FILTER (WHERE jsonb_array_length(w.taken) > 0), count(*) FILTER (WHERE `+unused+`)`+reviewed,
		r.today(), v.ID, reach.List(ctx)).Scan(&out.Users, &out.Answered, &out.Taken, &out.Unused)
}

func startReview(ctx context.Context, tx pgx.Tx, c change.Record, r rules) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	till := r.today().Add(r.ReviewDays)
	added, err := tx.Exec(ctx, `INSERT INTO access.review (id, starts_on, answers_until, change_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, id, r.today(), till, c.ID)
	if err != nil {
		return err
	}
	if added.RowsAffected() == 0 {
		return problem(http.StatusConflict, "review_open", "a review is open already")
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.review", ID: id, New: map[string]any{"starts_on": r.today(), "answers_until": till}})
}

func (m *Module) StartReview(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record) error {
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	if err := startReview(ctx, tx, c, r); err != nil {
		return err
	}
	return m.tellReview(ctx, tx, keys, r)
}

func (m *Module) tellReview(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r rules) error {
	return m.tellThose(ctx, tx, keys, r, "access.review.answer", uuid.Nil, nil, reviewStarted, map[string]string{"time": r.moment(time.Now().AddDate(0, 0, r.ReviewDays))})
}

func (m *Module) ReviewUsers(ctx context.Context, i *program.Institution, p coreapi.ListReviewUsersParams) (coreapi.ReviewUserList, error) {
	none := coreapi.ReviewUserList{Items: []coreapi.ReviewUser{}}
	me, err := Asks(ctx)
	if err != nil {
		return none, err
	}
	v, known, err := lastReview(ctx, i.Pool)
	if err != nil || !known {
		return none, err
	}
	name, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return none, err
	}
	below, err := officesBelow(ctx, i.Pool, p.Below)
	if err != nil {
		return none, err
	}
	today := me.rules.today()
	const and = ` AND NOT EXISTS (SELECT FROM unnest($4::text[]) x WHERE position(x IN lower(u.first_name || ' ' || u.last_name || ' ' || u.username)) = 0)
		AND ($5::uuid[] IS NULL OR u.office_id = ANY($5)) AND ($6::text IS NULL OR (w.answer IS NULL) = ($6 = 'open')) `
	args := []any{today, v.ID, reach.List(ctx), listing.Words(p.Search), below, p.State}
	limit := listing.Limit(p.Limit)
	rows, err := i.Pool.Query(ctx, `
		SELECT u.id, u.first_name || ' ' || u.last_name, u.username, u.office_id, p.signed_in_at, coalesce(p.locked_until > clock_timestamp(), false), `+unused+`,
			EXISTS (SELECT FROM access.administrator x WHERE x.user_id = u.id), nullif(w.answer, 'none'), w.taken, w.note, w.answer IS NOT NULL,
			(SELECT b.first_name || ' ' || b.last_name FROM access.user_account b WHERE b.id = w.by_user)`+reviewed+and+`
			AND ($7::uuid IS NULL OR (lower(u.first_name || ' ' || u.last_name), u.id) > ($8, $7))
		ORDER BY lower(u.first_name || ' ' || u.last_name), u.id LIMIT $9`, append(args, after, name, limit+1)...)
	if err != nil {
		return none, err
	}
	out := none
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (u coreapi.ReviewUser, err error) {
		var locked, old, administrator, answered bool
		var taken *[]string
		err = r.Scan(&u.User.Id, &u.User.Name, &u.Username, &u.Office.Id, &u.LastSignIn, &locked, &old, &administrator, &u.Answer, &taken, &u.Note, &answered, &u.By)
		u.Findings, u.Own, u.Roles = []coreapi.ReviewFinding{}, u.User.Id == me.ID, []coreapi.UserRole{}
		for finding, yes := range map[coreapi.ReviewFinding]bool{coreapi.ReviewFindingLocked: locked, coreapi.ReviewFindingUnused: old, coreapi.ReviewFindingAdministrator: administrator} {
			if yes {
				u.Findings = append(u.Findings, finding)
			}
		}
		if answered {
			u.Taken = taken
			if u.Answer == nil { // nobody answered in time
				ended := coreapi.Take
				u.Answer = &ended
			}
		}
		return u, err
	})
	if err != nil {
		return none, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		out.Next = listing.Cursor{Sort: strings.ToLower(last.User.Name), ID: last.User.Id}.Text()
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, u := range out.Items {
		ids[n] = u.User.Id
	}
	roles, err := userRoles(ctx, i.Pool, today, ids)
	if err != nil {
		return none, err
	}
	pairs, err := together(ctx, i.Pool, today)
	if err != nil {
		return none, err
	}
	for n := range out.Items {
		u := &out.Items[n]
		if list := roles[u.User.Id]; list != nil {
			u.Roles = list
		}
		if len(u.Roles) > 1 {
			u.Findings = append(u.Findings, coreapi.ReviewFindingSeveralRoles)
		}
		if slices.ContainsFunc(pairs, func(p pair) bool { return p.who == u.User.Id }) {
			u.Findings = append(u.Findings, coreapi.ReviewFindingTogether)
		}
		slices.Sort(u.Findings)
	}
	if err := nameOffices(ctx, i.Pool, out.Items, func(u *coreapi.ReviewUser) *coreapi.Named { return &u.Office }); err != nil {
		return none, err
	}
	return out, i.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT`+reviewed+and+` LIMIT $7) x`, append(args, listing.MostCounted)...).Scan(&out.Count)
}

// AnswerReview keeps the roles of a user or ends some at once.
func (m *Module) AnswerReview(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ReviewAnswerInput) error {
	if c.Actor.ID == id {
		return errSelf
	}
	r, err := readRules(ctx, tx)
	if err != nil {
		return err
	}
	v, known, err := lastReview(ctx, tx)
	if err != nil {
		return err
	}
	if !known || !v.Open || v.Till.Before(r.today()) {
		return problem(http.StatusConflict, "review_closed", "no review is open")
	}
	note := ""
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	return m.endRoles(ctx, tx, c, r, v, id, in.Take, "keep", note)
}

// endRoles saves the answer about one user. Taking nothing keeps everything.
func (m *Module) endRoles(ctx context.Context, tx pgx.Tx, c change.Record, r rules, v review, id uuid.UUID, take []uuid.UUID, answer, note string) error {
	u, err := readUser(ctx, tx, id)
	if err != nil {
		return err
	}
	if u == nil {
		return record.NotFound
	}
	list, err := userRoles(ctx, tx, r.today(), []uuid.UUID{id})
	if err != nil {
		return err
	}
	taken := []string{}
	for _, role := range list[id] {
		if slices.Contains(take, role.Role.Id) && !slices.Contains(taken, role.Role.Name) {
			taken = append(taken, role.Role.Name)
		}
	}
	for _, role := range take {
		if !slices.ContainsFunc(list[id], func(r coreapi.UserRole) bool { return r.Role.Id == role }) {
			return httpapi.Wrong("take", "role_unknown", "the user does not have this role any more")
		}
	}
	if answer == "keep" && len(taken) > 0 {
		answer = "take"
	}
	// One answer for each user, also when two managers answer at once.
	added, err := tx.Exec(ctx, `
		INSERT INTO access.review_answer (review_id, user_id, answer, taken, note, by_user, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
		v.ID, id, answer, taken, note, person(c.Actor), c.ID)
	if err != nil {
		return err
	}
	if added.RowsAffected() == 0 {
		return problem(http.StatusConflict, "answered_already", "somebody answered for this user already")
	}
	if len(taken) > 0 {
		if err := keepAdministrators(ctx, tx, r.today(), func() error {
			if _, err := tx.Exec(ctx, `UPDATE access.user_account SET change_id = $2, version = version + 1 WHERE id = $1`, id, c.ID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM access.user_role WHERE user_id = $1 AND role_id = ANY($2) AND coalesce(ends_on, 'infinity') >= $3::date`, id, take, r.today())
			return err
		}); err != nil {
			return err
		}
		if err := live.Tell(ctx, tx, id, "session"); err != nil {
			return err
		}
	}
	home, err := uuid.Parse(u.Office)
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "access.user_account", ID: id, Office: home,
		New: map[string]any{"username": u.Username, "access_review": answer, "roles_ended": taken, "note": note}})
}

// KeepReviews starts a review when it is time and ends the roles for which
// nobody answered. It runs on the worker.
func (m *Module) KeepReviews(ctx context.Context, i *program.Institution) error {
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return err
	}
	v, known, err := lastReview(ctx, i.Pool)
	if err != nil {
		return err
	}
	if known && v.Open {
		if v.Till.Before(r.today()) {
			return m.closeReview(ctx, i, r, v)
		}
		return nil
	}
	last, err := time.Parse(time.DateOnly, v.From.String())
	if known && err != nil {
		return err
	}
	if !known {
		var first *time.Time
		if err := i.Pool.QueryRow(ctx, `SELECT made_at FROM access.matrix_version WHERE number = 1`).Scan(&first); errors.Is(err, pgx.ErrNoRows) {
			return nil // nobody has a role yet
		} else if err != nil {
			return err
		}
		last = *first
	}
	if time.Now().Before(last.AddDate(0, r.ReviewMonths, 0)) {
		return nil
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		c, err := onServer(ctx, tx, "access.review.start")
		if err != nil {
			return err
		}
		if err := startReview(ctx, tx, c, r); err != nil {
			return err
		}
		return m.tellReview(ctx, tx, keys, r)
	})
	var p httpapi.Problem
	if errors.As(err, &p) { // another worker was faster
		return nil
	}
	return err
}

func onServer(ctx context.Context, tx pgx.Tx, name string) (change.Record, error) {
	date, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return change.Record{}, err
	}
	return change.OnServer(ctx, tx, actionName(name), date, change.ServerWork)
}

func (m *Module) closeReview(ctx context.Context, i *program.Institution, r rules, v review) error {
	rows, err := i.Pool.Query(ctx, `SELECT u.id`+reviewed+`AND w.user_id IS NULL ORDER BY u.id`, r.today(), v.ID, nil)
	if err != nil {
		return err
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range left {
		err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
			c, err := onServer(ctx, tx, "access.review.answer")
			if err != nil {
				return err
			}
			list, err := userRoles(ctx, tx, r.today(), []uuid.UUID{id})
			if err != nil {
				return err
			}
			var take []uuid.UUID
			for _, role := range list[id] {
				take = append(take, role.Role.Id)
			}
			err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
				return m.endRoles(ctx, tx, c, r, v, id, take, "none", "Nobody answered in time")
			})
			if errors.Is(err, errLast) {
				return m.endRoles(ctx, tx, c, r, v, id, nil, "none", "Nobody answered in time. The roles stay, because two administrators are needed")
			}
			return err
		})
		var p httpapi.Problem
		if err != nil && !errors.As(err, &p) { // answered at this moment
			return err
		}
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, `UPDATE access.review SET closed_at = clock_timestamp() WHERE id = $1 AND closed_at IS NULL`, v.ID)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		c, err := onServer(ctx, tx, "access.review.start")
		if err != nil {
			return err
		}
		return audit.Changed(ctx, tx, c, audit.Line{Record: "access.review", ID: v.ID, New: map[string]any{"closed": true, "without_answer": len(left)}})
	})
}
