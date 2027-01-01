package delivery

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/message/internal/texts"
	"binascore.local/backend/platform/inside"
)

// SendCode sends a one-time code while the core waits. It takes no line and
// its text is never written down: the code is only in the memory of this call.
func (s *Service) SendCode(ctx context.Context, c inside.Code) (inside.Sent, error) {
	r, known := s.rule(c.Kind)
	if !known {
		if err := s.Refresh(ctx); err != nil {
			return inside.Sent{}, err
		}
		if r, known = s.rule(c.Kind); !known {
			return inside.Sent{Problem: noText}, nil
		}
	}
	way, to := inside.SMS, c.Phone
	if c.Email != "" { // no other way proves this address
		way, to, r.Second = inside.Email, c.Email, ""
	}
	who := person{Phone: c.Phone, Email: c.Email}
	sealed, err := s.seal(ctx, c.ID, who)
	if err != nil {
		return inside.Sent{}, err
	}
	now := time.Now()
	var secondAt *time.Time
	if r.Second != "" && s.connection(inside.SMS).Reports {
		at := now.Add(time.Duration(r.SecondAfter) * time.Second)
		secondAt = &at
	}
	var sending uuid.UUID
	added := false
	if err := pgx.BeginFunc(ctx, s.in.Pool, func(tx pgx.Tx) (err error) {
		if added, err = addMessage(ctx, tx, c.ID, c.Kind, inside.CodeClass, c.Language, sealed, secondAt); err != nil || !added {
			return err
		}
		sending, err = addSending(ctx, tx, c.ID, c.Kind, inside.CodeClass, way, to, false, now.Add(time.Minute), nil)
		return err
	}); err != nil {
		return inside.Sent{}, err
	}
	if !added {
		return inside.Sent{}, inside.Refusal{Status: 409, Code: "sent_before", Message: "this code was sent before"}
	}
	answer, err := s.handCode(ctx, sending, way, r, c.Language, to, c.Code)
	if err == nil {
		return answer, nil
	}
	if err := s.fail(ctx, s.in.Pool, c.ID, sending, problemOf(err)); err != nil {
		return inside.Sent{}, err
	}
	if r.Second == "" {
		return inside.Sent{Problem: problemOf(err)}, nil
	}
	// The first company did not take it, so the second one gets it at once.
	if secondAt != nil {
		if first, err := s.decide(ctx, s.in.Pool, c.ID, "used"); err != nil || !first {
			return inside.Sent{OK: err == nil}, err
		}
	}
	return s.codeBySecond(ctx, c.ID, r, c.Language, c.Phone, c.Code)
}

func (s *Service) codeBySecond(ctx context.Context, message uuid.UUID, r inside.Rule, language, phone, code string) (inside.Sent, error) {
	sending, err := addSending(ctx, s.in.Pool, message, r.Kind, inside.CodeClass, r.Second, phone, true, time.Now().Add(time.Minute), nil)
	if err != nil {
		return inside.Sent{}, err
	}
	answer, err := s.handCode(ctx, sending, r.Second, r, language, phone, code)
	if err != nil {
		return inside.Sent{Problem: problemOf(err)}, s.fail(ctx, s.in.Pool, message, sending, problemOf(err))
	}
	return answer, nil
}

func (s *Service) handCode(ctx context.Context, sending uuid.UUID, connection string, r inside.Rule, language, phone, code string) (inside.Sent, error) {
	text, known := texts.Choose(r, language, s.now().MainLanguage)
	if !known {
		return inside.Sent{}, refused{noText}
	}
	body, err := texts.Fill(text.Body, map[string]string{"code": code})
	if err != nil {
		return inside.Sent{}, refused{noText}
	}
	// Somebody waits in front of the screen.
	short, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := s.hand(short, sending, connection, r.TextVersion, letter{id: sending, to: phone, title: text.Title, body: body}, false); err != nil {
		return inside.Sent{}, err
	}
	return inside.Sent{OK: true, Test: s.connection(connection).Sender == "test"}, nil
}

// secondCode asks the core for a new code, because the first one may still
// arrive later. The core ends the old one, and it says no when the person has
// signed in meanwhile.
func (s *Service) secondCode(ctx context.Context, m open, r inside.Rule, who person) error {
	ask, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	fresh, err := inside.Ask[inside.NewCode](ask, s.core, s.in, "POST", "/codes/"+m.ID.String()+"/again", struct{}{})
	if err != nil {
		return s.away(err) // it stays open and is tried again in ten seconds
	}
	how := "used"
	if !fresh.Needed {
		how = "not_needed"
	}
	if first, err := s.decide(ctx, s.in.Pool, m.ID, how); err != nil || !first || !fresh.Needed {
		return err
	}
	_, err = s.codeBySecond(ctx, m.ID, r, m.Language, who.Phone, fresh.Code)
	return err
}

// Try sends a test message and says at once how that went. It is not part of
// the delivery report.
func (s *Service) Try(ctx context.Context, t inside.TestMessage) (inside.Sent, error) {
	if err := s.Refresh(ctx); err != nil { // the connection may be new
		return inside.Sent{}, err
	}
	answer := inside.Sent{Text: t.Text}
	if t.Connection != inside.Email {
		answer.Parts = inside.Parts(t.Text)
	}
	out, c, err := s.sender(ctx, t.Connection)
	if err == nil {
		answer.Test = c.Sender == "test"
		_, err = out.send(ctx, letter{id: uuid.New(), to: t.To, title: t.Title, body: t.Text})
	}
	if err != nil {
		if !errors.As(err, new(refused)) {
			s.log.Warn("test message not sent", "connection", t.Connection, "error", err.Error())
		}
		answer.Problem = problemOf(err)
		return answer, nil
	}
	answer.OK = true
	return answer, nil
}
