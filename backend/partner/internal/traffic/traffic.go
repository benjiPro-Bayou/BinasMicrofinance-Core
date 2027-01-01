// Package traffic keeps what was sent to partners and what came back, and
// makes sure that no message goes out twice.
package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/partner/internal/forms"
	"binascore.local/backend/partner/internal/line"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Service sends for one institution.
type Service struct {
	in    *program.Institution
	lines *line.Lines
}

func New(in *program.Institution, lines *line.Lines) *Service { return &Service{in, lines} }

// hidden are values about people. The record shows only their last signs.
var hidden = []string{"from_number", "from_name", "to_number", "to_name", "to_alias", "note", "bill_number", "bill_reference", "extra"}

func hide(values map[string]string, names ...string) map[string]string {
	out := maps.Clone(values)
	for _, name := range names {
		if out[name] != "" {
			out[name] = strings.ReplaceAll(personal.Hide(out[name], 3), "•", "x")
		}
	}
	return out
}

// shown writes a message as people may see it.
func shown(kind string, s inside.PartnerService, values map[string]string) inside.PartnerPreviewed {
	if kind == Played {
		kind = forms.JSON // any form does
	}
	m, err := forms.Build(kind, s, hide(values, hidden...))
	if err != nil { // such as letters in a field for digits
		digits := maps.Clone(values)
		for _, name := range hidden {
			if digits[name] != "" {
				digits[name] = strings.Repeat("0", len([]rune(digits[name])))
			}
		}
		if m, err = forms.Build(kind, s, digits); err != nil {
			return inside.PartnerPreviewed{Body: err.Error()}
		}
	}
	return inside.PartnerPreviewed{Head: strings.TrimSpace(m.Method + " " + m.Path), Body: string(m.Body)}
}

// Preview shows a message without sending it, or what is wrong in the settings.
func Preview(p inside.PartnerPreview) (inside.PartnerPreviewed, error) {
	if _, err := forms.Build(p.Type, p.Service, p.Values); p.Type != Played && err != nil {
		return inside.PartnerPreviewed{}, inside.Refusal{Status: http.StatusUnprocessableEntity, Code: "message_wrong", Message: err.Error()}
	}
	return shown(p.Type, p.Service, p.Values), nil
}

// saveTime is enough to write down an answer, also while the program stops.
const saveTime = 10 * time.Second

// Call sends one message, at most once for each number.
func (s *Service) Call(ctx context.Context, c inside.PartnerCall) (inside.PartnerResult, error) {
	if c.ID.Version() != 7 {
		return inside.PartnerResult{}, inside.Refusal{Status: http.StatusBadRequest, Code: "id_form", Message: "a message needs a UUID of version 7"}
	}
	view := shown(c.Line.Type, c.Service, c.Values)
	done, err := s.in.Pool.Exec(ctx, `INSERT INTO traffic.message (id, partner_id, service, moves_money, test, reference, amount, sent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`, c.ID, c.PartnerID, c.Service.Service, c.MovesMoney, c.Line.Test, c.Reference, c.Amount, strings.TrimSpace(view.Head+"\n"+view.Body))
	if err != nil {
		return inside.PartnerResult{}, err
	}
	if done.RowsAffected() == 0 {
		return s.before(ctx, c.ID)
	}
	// Once it is on its way, nobody can call it back. Who asked may go away,
	// but the answer is still written down.
	on := context.WithoutCancel(ctx)
	tries := 1
	if !c.MovesMoney {
		tries = min(max(c.Tries, 1), 5)
	}
	var r inside.PartnerResult
	for n := range tries {
		if c.Line.Type == Played {
			r = played(c)
		} else {
			r = s.lines.Send(on, c.Line, c.Service, c.Values)
		}
		if r.Result == inside.ResultPaid || r.Result == inside.ResultFailed || r.Code != "" || r.Problem == line.WrongSetting || n == tries-1 || ctx.Err() != nil {
			break
		}
	}
	answered, err := json.Marshal(hide(r.Found, "name", "number", "token", "balance", "text"))
	if err != nil {
		return r, err
	}
	save, cancel := context.WithTimeout(on, saveTime)
	defer cancel()
	if _, err := s.in.Pool.Exec(save, `UPDATE traffic.message SET result = $2, code = left($3, 60), problem = $4, took_ms = $5, answered = $6 WHERE id = $1 AND result IS NULL`,
		c.ID, r.Result, r.Code, r.Problem, r.TookMs, string(answered)); err != nil {
		// The partner answered, but the record does not know it. The core gets
		// the answer all the same.
		return r, errors.Join(ErrNotKept, err)
	}
	return r, nil
}

// ErrNotKept: the answer is right, and only writing it down failed.
var ErrNotKept = errors.New("traffic: the answer could not be written down")

// before gives what came of a message that was sent already. What the partner
// said about a name is not kept, so it is not repeated.
func (s *Service) before(ctx context.Context, id uuid.UUID) (r inside.PartnerResult, err error) {
	var result *string
	var took *int
	if err := s.in.Pool.QueryRow(ctx, `SELECT result, code, problem, took_ms FROM traffic.message WHERE id = $1`, id).Scan(&result, &r.Code, &r.Problem, &took); err != nil {
		return r, err
	}
	// Still on its way, or this program stopped in the middle.
	r.Result = inside.ResultUnknown
	if result != nil {
		r.Result = *result
	}
	if took != nil {
		r.TookMs = *took
	}
	return r, nil
}

// Came writes down what a partner asked us and what we said. People stay
// hidden in it, as in all messages.
func (s *Service) Came(ctx context.Context, partner uuid.UUID, service string, moves, test bool, reference, amount string, asked map[string]string, result, code string, took time.Duration, answered map[string]string) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	sent, err := json.Marshal(hide(asked, hidden...))
	if err != nil {
		return err
	}
	told, err := json.Marshal(hide(answered, "name", "balance", "free"))
	if err != nil {
		return err
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTime)
	defer cancel()
	_, err = s.in.Pool.Exec(save, `INSERT INTO traffic.message (id, partner_id, service, moves_money, test, came, reference, amount, sent, result, code, took_ms, answered)
		VALUES ($1, $2, $3, $4, $5, true, left($6, 60), left($7, 40), $8, $9, left($10, 60), $11, $12)`, id, partner, service, moves, test, reference, amount, string(sent), result, code, took.Milliseconds(), string(told))
	return err
}

const pageOf = 50

// Messages gives the record of a partner, the newest first.
func (s *Service) Messages(ctx context.Context, partner, before uuid.UUID, reference, result string) (out inside.PartnerMessages, err error) {
	if before == uuid.Nil {
		before = uuid.Max
	}
	rows, err := s.in.Pool.Query(ctx, `SELECT id, began_at, service, test, came, reference, amount, took_ms, result, code, problem, sent, answered FROM traffic.message
		WHERE partner_id = $1 AND id < $2 AND ($3 = '' OR reference = $3) AND ($4 = '' OR coalesce(result, 'unknown') = $4) ORDER BY id DESC LIMIT $5`, partner, before, reference, result, pageOf+1)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[inside.PartnerMessage])
	if len(out.Items) > pageOf {
		out.Items, out.More = slices.Clip(out.Items[:pageOf]), true
	}
	return out, err
}

// Health counts the payments to a partner since a moment.
func (s *Service) Health(ctx context.Context, partner uuid.UUID, since time.Time) (h inside.PartnerHealth, err error) {
	const these = ` FROM traffic.message WHERE partner_id = $1 AND id >= platform.first_key_of($2) AND began_at >= $2 AND moves_money AND NOT test AND NOT came`
	if err := s.in.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE result = 'paid'), count(*) FILTER (WHERE result IN ('failed', 'not_sent')), count(*) FILTER (WHERE coalesce(result, 'unknown') = 'unknown'),
		percentile_disc(0.5) WITHIN GROUP (ORDER BY took_ms)`+these, partner, since).Scan(&h.Payments, &h.Paid, &h.Failed, &h.Unknown, &h.UsualMs); err != nil {
		return h, err
	}
	rows, err := s.in.Pool.Query(ctx, `SELECT floor(extract(epoch FROM began_at - $2) / 3600)::integer, count(*)`+these+` GROUP BY 1`, partner, since)
	if err != nil {
		return h, err
	}
	h.Hours = map[int]int{}
	var hour, count int
	_, err = pgx.ForEachRow(rows, []any{&hour, &count}, func() error { h.Hours[hour] = count; return nil })
	return h, err
}

// Parts makes the tables for the coming weeks and removes what is past its time.
func (s *Service) Parts(ctx context.Context) error {
	if _, err := s.in.Pool.Exec(ctx, `SELECT platform.add_parts(120)`); err != nil {
		return err
	}
	_, err := s.in.Pool.Exec(ctx, `SELECT platform.remove_old_parts()`)
	return err
}

// Fetch reads a file of the day. It moves nothing, so it is not in the record;
// the core keeps the file with who fetched it.
func (s *Service) Fetch(ctx context.Context, f inside.PartnerFetch) inside.PartnerFile {
	content, err := s.lines.Fetch(ctx, f.Line, f.Path)
	switch {
	case errors.Is(err, line.ErrNoFile):
		return inside.PartnerFile{Problem: "not_there"}
	case err != nil:
		return inside.PartnerFile{Problem: line.Trouble(err)}
	}
	return inside.PartnerFile{Content: content}
}
