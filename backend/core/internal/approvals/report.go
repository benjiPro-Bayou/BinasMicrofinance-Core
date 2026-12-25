package approvals

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

// Report counts the requests that were made in some days.
func (m *Module) Report(ctx context.Context, i *program.Institution, p coreapi.GetApprovalReportParams) (coreapi.ApprovalReport, error) {
	out := coreapi.ApprovalReport{Actions: []coreapi.ApprovalActionCounts{}, Pairs: []coreapi.ApprovalPair{}}
	today, name, err := access.Clock(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return out, err
	}
	until := today
	if p.Until != nil {
		until = *p.Until
	}
	from := until.Add(-6)
	if p.From != nil {
		from = *p.From
	}
	if until.Before(from) {
		return out, httpapi.Wrong("until", "date_order", "the last day is before the first")
	}
	if from.Add(92).Before(until) {
		return out, httpapi.Wrong("from", "range_too_long", "choose at most 92 days")
	}
	start, err := time.ParseInLocation(time.DateOnly, from.String(), zone)
	if err != nil {
		return out, err
	}
	end, err := time.ParseInLocation(time.DateOnly, until.Add(1).String(), zone)
	if err != nil {
		return out, err
	}
	offices := reach.List(ctx)
	if p.Below != nil {
		below, err := organisation.OfficesBelow(ctx, i.Pool, *p.Below)
		if err != nil {
			return out, err
		}
		if offices != nil {
			below = slices.DeleteFunc(below, func(o uuid.UUID) bool { return !slices.Contains(offices, o) })
		}
		offices = below
	}
	secret, err := m.access.Secret(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	const chosen = ` r.id >= platform.first_key_of($1) AND r.id < platform.first_key_of($2) AND ($3::uuid[] IS NULL OR r.office_id = ANY($3))
			AND NOT EXISTS (SELECT FROM unnest($4::text[]) x WHERE starts_with(r.action, x || '.'))`
	rows, err := i.Pool.Query(ctx, `
		SELECT r.action, count(*), count(*) FILTER (WHERE r.state = 'approved'), count(*) FILTER (WHERE r.state = 'rejected'),
			count(*) FILTER (WHERE r.state IN ('sent_back', 'corrected')), count(*) FILTER (WHERE r.state = 'taken_back'),
			count(*) FILTER (WHERE r.state = 'ended'), count(*) FILTER (WHERE r.state = 'waiting'),
			(percentile_disc(0.5) WITHIN GROUP (ORDER BY ceil(extract(epoch FROM a.at - r.asked_at) / 60)))::integer
		FROM approvals.request r LEFT JOIN LATERAL (
			SELECT min(s.at) AS at FROM approvals.step s WHERE s.request_id = r.id AND s.what IN ('approved', 'rejected', 'sent_back', 'against', 'abstained')) a ON true
		WHERE`+chosen+` GROUP BY ROLLUP (r.action) ORDER BY r.action NULLS FIRST`, start, end, offices, secret)
	if err != nil {
		return out, err
	}
	var what *string
	var c coreapi.ApprovalCounts
	if _, err := pgx.ForEachRow(rows, []any{&what, &c.Asked, &c.Approved, &c.Rejected, &c.SentBack, &c.TakenBack, &c.Ended, &c.Waiting, &c.MiddleMinutes}, func() error {
		if one := c; what == nil {
			out.All = one
		} else {
			out.Actions = append(out.Actions, coreapi.ApprovalActionCounts{Text: m.access.TextOf(action.Name(*what)), Counts: one})
		}
		c.MiddleMinutes = nil
		return nil
	}); err != nil {
		return out, err
	}
	rows, err = i.Pool.Query(ctx, `
		SELECT r.maker_id, s.user_id, count(*), count(*) FILTER (WHERE s.what <> 'approved')
		FROM approvals.request r JOIN approvals.step s ON s.request_id = r.id AND s.what IN ('approved', 'rejected', 'sent_back', 'against', 'abstained')
		WHERE`+chosen+` GROUP BY 1, 2 ORDER BY 3 DESC, 1, 2 LIMIT 100`, start, end, offices, secret)
	if err != nil {
		return out, err
	}
	var maker, checker uuid.UUID
	var n, no int
	var people [][2]uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&maker, &checker, &n, &no}, func() error {
		people = append(people, [2]uuid.UUID{maker, checker})
		out.Pairs = append(out.Pairs, coreapi.ApprovalPair{Answers: n, Refused: no})
		return nil
	}); err != nil {
		return out, err
	}
	names, err := access.Names(ctx, i.Pool, slices.Concat(slices.Collect(func(yield func([]uuid.UUID) bool) {
		for _, p := range people {
			if !yield(p[:]) {
				return
			}
		}
	})...))
	for k, p := range people {
		out.Pairs[k].Maker, out.Pairs[k].Checker = names[p[0]], names[p[1]]
	}
	return out, err
}
