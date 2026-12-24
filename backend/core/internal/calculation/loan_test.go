package calculation

import (
	"fmt"
	"slices"
	"testing"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

type knownLoans struct {
	Schedules []struct {
		Name  string
		Terms Terms
		Plan  [][]string // day, principal, interest, fees, tax
	}
	Lives []struct {
		Name     string
		Contract Contract
		Events   []Event
		On       day.Date
		Dues     []struct {
			Number  int
			On      string
			Amounts []string // penalty, fee, tax, interest, principal
			Open    string
		}
		Future                    []struct{ On, Open string }
		Left, Accrued, Held, Back string
		End                       string // what it costs to end the loan
		Late                      int
	}
	Costs []struct {
		Name            string
		Unit            Unit
		Every           int
		Flows           []Movement
		Rate, Effective string
	}
}

func TestKnownSchedules(t *testing.T) {
	var file knownLoans
	known(t, "known_loans.json", &file)
	if len(file.Schedules) < 100 {
		t.Fatal("too few known results")
	}
	for _, x := range file.Schedules {
		t.Run(x.Name, func(t *testing.T) {
			// Criterion A14.8: the calculator, the application and the running
			// loan take the plan from the same place.
			plan, err := Schedule(x.Terms.Loan)
			if err != nil {
				t.Fatal(err)
			}
			o, err := x.Terms.Offer()
			if err != nil {
				t.Fatal(err)
			}
			if len(plan) != len(x.Plan) {
				t.Fatalf("%d installments, expected %d", len(plan), len(x.Plan))
			}
			for n, row := range x.Plan {
				same(t, "due", plan[n].Due, row[0])
				same(t, row[0]+" principal", plan[n].Principal, row[1])
				same(t, row[0]+" interest", plan[n].Interest, row[2])
				same(t, row[0]+" fees", o.Plan[n].Fees, row[3])
				same(t, row[0]+" tax", o.Plan[n].Tax, row[4])
			}
			for _, r := range []Recount{Never, ByDay} {
				if x.Terms.Loan.Flat && r != Never {
					continue
				}
				s, err := (Contract{Terms: x.Terms, Order: usual, Extra: ExtraNext, Recount: r}).State(nil, x.Terms.Loan.Paid)
				if err != nil {
					t.Fatal(err)
				}
				if len(s.Future) != len(plan) {
					t.Fatalf("the running loan has %d installments", len(s.Future))
				}
				for n, d := range s.Future {
					same(t, "running loan", d.Total(), o.Plan[n].Total().String())
				}
			}
		})
	}
}

var usual = []Slot{{Kind: OfPenalty}, {Kind: OfFee}, {Kind: OfInterest}, {Kind: OfPrincipal}}

func TestKnownLives(t *testing.T) {
	var file knownLoans
	known(t, "known_loans.json", &file)
	if len(file.Lives) < 120 {
		t.Fatal("too few known results")
	}
	for _, x := range file.Lives {
		t.Run(x.Name, func(t *testing.T) {
			s, err := x.Contract.State(x.Events, x.On)
			if err != nil {
				t.Fatal(err)
			}
			for n, w := range x.Dues {
				if n >= len(s.Dues) {
					t.Fatalf("%d are due, expected %d", len(s.Dues), len(x.Dues))
				}
				g := s.Dues[n]
				what := fmt.Sprintf("number %d on %s", w.Number, w.On)
				same(t, "due", fmt.Sprintf("number %d on %s", g.Number, g.On), what)
				for i, v := range []decimal.Decimal{g.Penalty, g.Fee, g.Tax, g.Interest, g.Principal} {
					same(t, what+[]string{" penalty", " fee", " tax", " interest", " principal"}[i], v, w.Amounts[i])
				}
				same(t, what+" open", g.Open().Total(), w.Open)
			}
			if len(s.Dues) != len(x.Dues) || len(s.Future) != len(x.Future) {
				t.Fatalf("%d are due and %d to come, expected %d and %d", len(s.Dues), len(s.Future), len(x.Dues), len(x.Future))
			}
			for n, w := range x.Future {
				same(t, "to come", s.Future[n].On, w.On)
				same(t, "to come on "+w.On, s.Future[n].Open().Total(), w.Open)
			}
			same(t, "left", s.Left, x.Left)
			same(t, "accrued", s.Accrued, x.Accrued)
			same(t, "held", s.Held, x.Held)
			same(t, "late days", s.Late, fmt.Sprint(x.Late))

			// Criterion A14.4: known before the client says yes, and exactly
			// enough when it is paid.
			end, err := x.Contract.Settle(x.Events, x.On)
			if (err == nil) != (x.End != "") {
				t.Fatal("to end the loan", err, x.End)
			}
			if err == nil {
				same(t, "to end the loan", end.Total, x.End)
			}
			if err == nil && end.Total.IsPositive() {
				for _, less := range []string{"0", "0.01"} {
					all := append(slices.Clone(x.Events), Event{Date: x.On, Kind: Close, Amount: end.Total.Sub(d(less))})
					all = slices.DeleteFunc(all, func(e Event) bool { return x.On.Before(e.Date) })
					closed, err := x.Contract.State(all, x.On.Add(100))
					if less != "0" {
						if err == nil {
							t.Error("the loan ended with a cent less")
						}
						continue
					}
					if err != nil {
						t.Fatal(err)
					}
					if closed.Ended != x.On || !closed.Owed().Total().IsZero() || !closed.Left.IsZero() || !closed.Held.IsZero() {
						t.Error("the loan did not end", closed.Ended, closed.Owed(), closed.Left, closed.Held)
					}
					allMoney(t, all, closed)
				}
			}

			back := allMoney(t, x.Events, s)
			same(t, "back", back, x.Back)
		})
	}
}

// allMoney checks that every cent of the client has a place.
func allMoney(t *testing.T, events []Event, s State) (back decimal.Decimal) {
	t.Helper()
	in, applied := decimal.Zero, s.Held
	for _, e := range events {
		if !s.On.Before(e.Date) && (e.Kind == Pay || e.Kind == Close) {
			in = in.Add(e.Amount)
		}
	}
	paid := Amounts{}
	for _, p := range s.Payments {
		applied, back, paid = applied.Add(p.Paid.Total()).Add(p.Back), back.Add(p.Back), paid.Add(p.Paid)
	}
	same(t, "all money", applied, in.String())
	for _, d := range append(slices.Clone(s.Dues), s.Future...) {
		paid = paid.Sub(d.Paid)
	}
	for _, k := range kinds {
		if k != OfPrincipal && !paid.of(k).IsZero() {
			t.Error("paid twice or lost", k, paid.of(k))
		}
	}
	return back
}

func TestKnownCosts(t *testing.T) {
	var file knownLoans
	known(t, "known_loans.json", &file)
	for _, x := range file.Costs {
		rate, effective, err := TrueCost(x.Flows, x.Every, x.Unit)
		if err != nil {
			t.Fatal(x.Name, err)
		}
		same(t, x.Name, rate, x.Rate)
		same(t, x.Name+", effective", effective, x.Effective)
	}
}
