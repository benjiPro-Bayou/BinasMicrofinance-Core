package change_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/testdb"
)

var ctx = context.Background()

func setup(t *testing.T) (testdb.Database, change.Runner) {
	db := testdb.New(t)
	db.Exec(t, `CREATE TABLE public.payment (change_id uuid REFERENCES platform.change, amount platform.amount);
		GRANT INSERT, SELECT ON public.payment TO binas_app`)
	date, _ := day.Parse("2026-12-24")
	return db, change.Runner{
		BusinessDate: func(context.Context, pgx.Tx) (day.Date, error) { return date, nil },
		Fingerprint:  func(b []byte) []byte { s := sha256.Sum256(b); return s[:] },
		MoneyAllowed: func() error { return nil },
	}
}

func request(t *testing.T, content string) change.Request {
	number, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return change.Request{Number: number, Action: "sample.payment.create", Kind: action.Money, Content: []byte(content),
		Actor:    change.Actor{Kind: change.User, ID: uuid.New()},
		Approval: change.Approval{NoReason: change.ApprovalsNotBuilt}}
}

func pay(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO public.payment VALUES ($1, 185.00)`, c.ID); err != nil {
		return change.Answer{}, err
	}
	err := audit.Changed(ctx, tx, c, audit.Line{Record: "sample.payment", New: map[string]string{"amount": "185.00"}})
	return change.Answer{Status: 201, Body: []byte(`{"payment":"` + c.ID.String() + `"}`)}, err
}

// Criterion A11.2, for the protection itself. The ledger repeats it in 1I with
// a real payment.
func TestTheSameRequestTenTimes(t *testing.T) {
	db, runner := setup(t)
	for _, together := range []bool{false, true} {
		q := request(t, `{"amount":"185.00"}`)
		before := db.Count(t, `SELECT count(*) FROM public.payment`)
		answers, repeats := map[string]int{}, 0
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range 10 {
			send := func() {
				a, repeated, err := runner.Do(ctx, db.App, q, pay)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					t.Error(err)
				}
				answers[string(a.Body)]++
				if repeated {
					repeats++
				}
			}
			if together {
				wg.Go(send)
			} else {
				send()
			}
		}
		wg.Wait()
		if n := db.Count(t, `SELECT count(*) FROM public.payment`) - before; n != 1 {
			t.Errorf("together=%v: %d payments", together, n)
		}
		if len(answers) != 1 || repeats != 9 {
			t.Errorf("together=%v: answers %v, %d repeats", together, answers, repeats)
		}
	}
}

func TestAFailedTryCanBeRepeated(t *testing.T) {
	db, runner := setup(t)
	q := request(t, `x`)
	broken := errors.New("broken")
	_, _, err := runner.Do(ctx, db.App, q, func(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
		if _, err := pay(ctx, tx, c); err != nil {
			t.Fatal(err)
		}
		return change.Answer{}, broken
	})
	if !errors.Is(err, broken) {
		t.Fatal(err)
	}
	if n := db.Count(t, `SELECT (SELECT count(*) FROM public.payment) + (SELECT count(*) FROM platform.change)`); n != 0 {
		t.Errorf("the failed try left %d rows", n)
	}
	if _, repeated, err := runner.Do(ctx, db.App, q, pay); err != nil || repeated {
		t.Errorf("second try: %v, %v", repeated, err)
	}
}

func TestOneNumberForTwoThings(t *testing.T) {
	db, runner := setup(t)
	q := request(t, `{"amount":"185.00"}`)
	if _, _, err := runner.Do(ctx, db.App, q, pay); err != nil {
		t.Fatal(err)
	}
	other := q
	other.Content = []byte(`{"amount":"1850.00"}`)
	if _, _, err := runner.Do(ctx, db.App, other, pay); !errors.Is(err, change.ErrNumberReused) {
		t.Errorf("other content: %v", err)
	}
	other = q
	other.Action = "sample.payment.reverse"
	if _, _, err := runner.Do(ctx, db.App, other, pay); !errors.Is(err, change.ErrNumberReused) {
		t.Errorf("other action: %v", err)
	}
	// Somebody else who sends the same number neither sees nor blocks the first one.
	other = q
	other.Actor.ID = uuid.New()
	if _, repeated, err := runner.Do(ctx, db.App, other, pay); err != nil || repeated {
		t.Errorf("other person: %v, %v", repeated, err)
	}
}

func TestRequestNumberForm(t *testing.T) {
	db, runner := setup(t)
	at := func(moment time.Time) uuid.UUID {
		n, _ := uuid.NewV7()
		ms := uint64(moment.UnixMilli())
		for i := range 6 {
			n[i] = byte(ms >> (40 - 8*i))
		}
		return n
	}
	now := time.Now()
	for name, c := range map[string]struct {
		number uuid.UUID
		want   error
	}{
		"missing":          {uuid.Nil, change.ErrNumberMissing},
		"version 4":        {uuid.New(), change.ErrNumberForm},
		"36 days old":      {at(now.AddDate(0, 0, -36)), change.ErrNumberTime},
		"in 2 days":        {at(now.AddDate(0, 0, 2)), change.ErrNumberTime},
		"34 days old":      {at(now.AddDate(0, 0, -34)), nil},
		"clock 23 h ahead": {at(now.Add(23 * time.Hour)), nil},
	} {
		q := request(t, name)
		q.Number = c.number
		if _, _, err := runner.Do(ctx, db.App, q, pay); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAnswerIsGivenOnce(t *testing.T) {
	db, runner := setup(t)
	if _, _, err := runner.Do(ctx, db.App, request(t, `x`), pay); err != nil {
		t.Fatal(err)
	}
	if _, err := db.App.Exec(ctx, `UPDATE platform.request SET answer_body = 'other'`); err == nil {
		t.Error("a saved answer was changed")
	}
}

func TestNoMoneyWhileItIsStopped(t *testing.T) {
	db, runner := setup(t)
	stopped := errors.New("stopped")
	runner.MoneyAllowed = func() error { return stopped }
	q := request(t, `x`)
	if _, _, err := runner.Do(ctx, db.App, q, pay); !errors.Is(err, stopped) {
		t.Errorf("money: %v", err)
	}
	q.Kind = action.Change
	if _, _, err := runner.Do(ctx, db.App, q, pay); err != nil {
		t.Errorf("a change without money: %v", err)
	}
	q.Kind = action.View
	if _, _, err := runner.Do(ctx, db.App, q, pay); err == nil {
		t.Error("a change was made under the name of reading")
	}
}
