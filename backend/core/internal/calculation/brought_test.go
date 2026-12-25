package calculation

import "testing"

// A loan that comes from another system goes on there as it would have gone on
// in the first one. Here both are this system, so they can be compared.
func TestLoanThatCameInTheMiddle(t *testing.T) {
	flat := sample(Never)
	flat.Terms.Loan.Flat = true
	for name, c := range map[string]Contract{"agreed": sample(Never), "daily": sample(ByDay), "by payment": sample(ByPayments), "flat": flat} {
		// Penalties that were paid there are not known, so the highest sum of
		// them would come later.
		c.Penalty.MostPercent = d("0")
		paid := []Event{pay("2026-02-15", "3667.20"), pay("2026-03-15", "2000")}
		was := look(t, c, paid, "2026-04-20")
		n := c
		l := &n.Terms.Loan
		b := &Brought{Accrued: was.Accrued}
		l.Paid, l.Principal, l.Count, l.Dates = date("2026-04-20"), was.Left, len(was.Future), nil
		for _, x := range was.Dues {
			if open := x.Open(); open.Total().IsPositive() {
				b.Dues, l.Principal = append(b.Dues, Arrear{On: x.On, Amounts: open}), l.Principal.Sub(open.Principal)
			}
		}
		for _, x := range was.Future {
			l.Dates, l.FlatInterest = append(l.Dates, DueDate{x.On, x.On}), l.FlatInterest.Add(x.Interest)
		}
		if !l.Flat {
			l.Fixed = was.Future[1].Principal.Add(was.Future[1].Interest)
		}
		n.Brought = b
		if len(b.Dues) != 2 {
			t.Fatalf("%s: %d late payments", name, len(b.Dues))
		}

		// Interest that late principal earned there is not known apart from the
		// agreed one, so it costs a little penalty from now on.
		near := d("0.05")
		if c.Recount != Never {
			near = d("0.5")
		}
		later := []Event{pay("2026-05-04", "1500"), pay("2026-06-15", "9000")}
		for _, on := range []string{"2026-04-20", "2026-04-21", "2026-05-10", "2026-06-20", "2026-09-01", "2027-02-01"} {
			a, z := look(t, c, append(paid, later...), on), look(t, n, later, on)
			if a.Late != z.Late || a.GroupDays() != z.GroupDays() {
				t.Errorf("%s on %s: %d days late, not %d", name, on, z.Late, a.Late)
			}
			for what, sums := range map[string][2]string{"left": {a.Left.String(), z.Left.String()}, "accrued": {a.Accrued.String(), z.Accrued.String()}, "owed": {a.Owed().Total().String(), z.Owed().Total().String()}, "penalties": {a.Owed().Penalty.String(), z.Owed().Penalty.String()}} {
				if d(sums[0]).Sub(d(sums[1])).Abs().GreaterThan(near) {
					t.Errorf("%s on %s: %s is %s, not %s", name, on, what, sums[1], sums[0])
				}
			}
		}
	}

	// All is late: nothing is to come, and the loan ends when it is paid.
	c := sample(ByDay)
	c.Terms.Loan.Principal, c.Terms.Loan.Paid = d("0"), date("2026-04-20")
	c.Brought = &Brought{Dues: []Arrear{{On: date("2026-01-01"), Amounts: Amounts{Principal: d("500"), Interest: d("20")}}}}
	s := look(t, c, nil, "2026-04-20")
	same(t, "left", s.Left, "500")
	if s.Late != 109 || len(s.Future) > 0 {
		t.Errorf("late for %d days, %d to come", s.Late, len(s.Future))
	}
	s = look(t, c, []Event{{Date: date("2026-04-20"), Kind: Pay, Amount: d("520")}}, "2026-04-21")
	if s.Left.IsPositive() || s.Ended != date("2026-04-20") {
		t.Errorf("after the payment: %s left, ended %s", s.Left, s.Ended)
	}

	// Money that waits pays the next payment on its day.
	c = sample(ByDay)
	c.Terms.Loan.Fixed = d("3667.20")
	c.Brought = &Brought{Held: d("3667.20")}
	if s = look(t, c, nil, "2026-02-16"); s.Late != 0 || !s.Held.IsZero() || s.Owed().Total().IsPositive() {
		t.Errorf("money that waited: %d days late, %s held", s.Late, s.Held)
	}
	for name, b := range map[string]Brought{"money and late": {Held: d("1"), Dues: []Arrear{{On: date("2026-01-01"), Amounts: Amounts{Principal: d("1")}}}}, "below zero": {Accrued: d("-1")}, "after": {Dues: []Arrear{{On: date("2026-01-16"), Amounts: Amounts{Fee: d("1")}}}}, "empty": {Dues: []Arrear{{On: date("2026-01-01")}}}} {
		if c.Brought = &b; c.valid() {
			t.Errorf("%s was taken", name)
		}
	}
}
