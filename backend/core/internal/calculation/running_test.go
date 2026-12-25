package calculation

import (
	"slices"
	"testing"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

func sample(recount Recount) Contract {
	return Contract{
		Terms: Terms{Loan: Loan{Principal: d("40000"), Rate: d("18"), Count: 12, Every: 1, Unit: Months, Paid: date("2026-01-15"), YearDays: 365, Decimals: 2}},
		Order: usual, Extra: ExtraNext, Recount: recount, CureAfter: 3,
		Penalty: Penalty{Rate: d("24"), On: OnBoth, After: 5, MostPercent: d("1"), YearDays: 365},
	}
}

func pay(on, amount string) Event { return Event{Date: date(on), Kind: Pay, Amount: d(amount)} }

func look(t *testing.T, c Contract, events []Event, on string) State {
	t.Helper()
	s, err := c.State(events, date(on))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Criterion A14.6: the order in which payments are entered does not matter,
// only their dates. What is wrong in the books is the difference.
func TestPaymentWithAnEarlierDate(t *testing.T) {
	for _, recount := range []Recount{Never, ByDay, ByPayments} {
		c := sample(recount)
		first, late, last := pay("2026-02-15", "3667.20"), pay("2026-03-15", "3667.20"), pay("2026-05-02", "4000")
		onTime := look(t, c, []Event{first, late, last}, "2026-05-20")
		entered := look(t, c, []Event{first, last, late}, "2026-05-20")
		without := look(t, c, []Event{first, last}, "2026-05-20")
		same(t, "left", entered.Left, onTime.Left.String())
		same(t, "owed", entered.Owed().Total(), onTime.Owed().Total().String())
		same(t, "earned", entered.Earned.Total(), onTime.Earned.Total().String())
		if !without.Earned.Penalty.GreaterThan(onTime.Earned.Penalty) {
			t.Error("the correction must take a penalty back")
		}
	}
}

// What is booked each day adds up to what the client owes at the end.
func TestIncomeByDay(t *testing.T) {
	events := []Event{pay("2026-02-15", "3667.20"), pay("2026-04-02", "2000"), pay("2026-05-20", "6000.55"), pay("2026-06-15", "9000"), {Date: date("2026-08-03"), Kind: Close, Amount: d("40000")}}
	for _, recount := range []Recount{Never, ByDay, ByPayments} {
		c := sample(recount)
		all, was := Amounts{}, Amounts{}
		most := decimal.Zero
		for on := date("2026-01-15"); on.Before(date("2026-08-10")); on = on.Add(1) {
			s, err := c.State(events, on)
			if err != nil {
				t.Fatal(err)
			}
			day := s.Earned.Sub(was)
			if day.Interest.LessThan(d("-0.01")) || day.Penalty.IsNegative() {
				t.Errorf("%s, %s: %s of interest and %s of penalty in one day", recount, on, day.Interest, day.Penalty)
			}
			all, was, most = all.Add(day), s.Earned, decimal.Max(most, day.Interest)
		}
		end := look(t, c, events, "2026-08-10")
		charged := decimal.Zero
		for _, x := range end.Dues {
			charged = charged.Add(x.Interest)
		}
		same(t, "interest", all.Interest, charged.String())
		if most.GreaterThan(d("20")) { // 40,000.00 at 18% is 19.73 a day
			t.Error("too much for one day", most)
		}
		allMoney(t, events, end)
		if end.Ended.String() != "2026-08-03" || !end.Left.IsZero() || !end.Held.IsZero() {
			t.Error("not ended", end.Ended, end.Left)
		}
	}
}

// Criterion A14.5, on every day of two years without a payment.
func TestPenaltyStops(t *testing.T) {
	for _, on := range []string{"2026-03-01", "2026-07-01", "2027-01-01", "2028-01-01"} {
		s := look(t, sample(ByDay), nil, on)
		if s.Earned.Penalty.GreaterThan(d("400")) {
			t.Error("above 1% of the loan:", s.Earned.Penalty)
		}
		if on > "2026-07" {
			same(t, "highest total", s.Earned.Penalty, "400")
		}
	}
	// Our own delay from the first due date on: no late day and no penalty.
	s := look(t, sample(ByDay), []Event{{Date: date("2026-02-10"), Kind: Excuse, Until: date("2026-03-01")}}, "2026-03-06")
	same(t, "late days", s.Late, "5")
	same(t, "no penalty yet", s.Earned.Penalty, "0")
	s = look(t, sample(ByDay), nil, "2026-03-06")
	same(t, "late days", s.Late, "19")
}

// A percentage of the late installment, once: 3,667.20 and 600.00 of interest.
func TestPenaltyOnce(t *testing.T) {
	c := sample(Never)
	c.Terms.Loan.EvenMonths, c.Terms.Loan.YearDays = true, 360
	for want, p := range map[string]Penalty{
		"73.34": {Percent: d("2"), On: OnBoth, After: 5}, // 73.344
		"100":   {Percent: d("2"), On: OnBoth, After: 5, OnceLeast: d("100")},
		"50":    {Percent: d("2"), On: OnBoth, After: 5, OnceMost: d("50")},
		"37":    {Percent: d("2"), On: OnInterest, After: 5, Amount: d("25")},
	} {
		c.Penalty = p
		same(t, "in time", look(t, c, nil, "2026-02-20").Earned.Penalty, "0")
		same(t, "late", look(t, c, nil, "2026-02-21").Earned.Penalty, want)
		// A part that comes later does not change it, and it does not grow.
		same(t, "later", look(t, c, []Event{pay("2026-02-25", "1000")}, "2026-03-14").Earned.Penalty, want)
	}
}

func TestChargeAndWaive(t *testing.T) {
	c := sample(ByDay)
	events := []Event{{Date: date("2026-02-01"), Kind: Charge, Of: OfFee, Amount: d("75")}, {Date: date("2026-04-20"), Kind: Waive, Of: OfPenalty, Amount: d("50")}}
	with, without := look(t, c, events, "2026-04-20"), look(t, c, nil, "2026-04-20")
	same(t, "penalty", without.Owed().Penalty.Sub(with.Owed().Penalty), "50")
	same(t, "earned less", without.Earned.Penalty.Sub(with.Earned.Penalty), "50")
	same(t, "fee", with.Owed().Fee, "75")
	same(t, "days late", with.Late, "78") // since the fee
	if _, err := c.State([]Event{{Date: date("2026-04-20"), Kind: Waive, Of: OfPenalty, Amount: d("5000")}}, date("2026-04-20")); err == nil {
		t.Error("more waived than there is")
	}
}

// Rule R13: new terms do not hide a late loan.
func TestLateDaysStay(t *testing.T) {
	c := sample(ByDay)
	loan := c.Terms.Loan
	loan.Count = 10
	events := []Event{{Date: date("2026-04-16"), Kind: Change, New: &NewTerms{Loan: loan, Everything: true}}}
	s := look(t, c, events, "2026-04-16")
	same(t, "late", s.Late, "0")
	same(t, "in its group", s.GroupDays(), "60")
	for n, on := range []string{"2026-05-16", "2026-06-16", "2026-07-16"} {
		same(t, "still", look(t, c, events, on).GroupDays(), "60")
		events = append(events, pay(on, look(t, c, events, on).Owed().Total().String()))
		s = look(t, c, events, on)
		same(t, "on time", s.OnTime, []string{"1", "2", "3"}[n])
	}
	same(t, "paid well again", s.GroupDays(), "0")

	// One late payment in between begins the count again.
	events = append(events[:2:2], pay("2026-06-20", "1"))
	s = look(t, c, events, "2026-06-20")
	same(t, "on time", s.OnTime, "0")
	same(t, "still", s.GroupDays(), "60")
}

// Criterion A16.6: from the day on which the client died nothing is added, and
// what was added until somebody told us is taken back.
func TestDeathOfAClient(t *testing.T) {
	for _, recount := range []Recount{Never, ByDay, ByPayments} {
		c := sample(recount)
		c.Early = EarlyEnd{Amount: d("500"), Percent: d("2"), AllInterest: true}
		paid := []Event{pay("2026-02-15", "3667.20")}
		died := append(slices.Clone(paid), Event{Date: date("2026-04-02"), Kind: Stop})
		before, then, now := look(t, c, paid, "2026-04-02"), look(t, c, died, "2026-04-02"), look(t, c, died, "2026-09-30")
		for _, s := range []State{then, now} {
			same(t, "left", s.Left, before.Left.String())
			same(t, "earned until the day", s.Earned.Total(), before.Earned.Total().String())
			same(t, "all is due", s.Owed().Total(), before.Left.Add(before.Earned.Total()).Sub(before.Payments[0].Paid.Interest).String())
			if len(s.Future) > 0 || !s.Accrued.IsZero() || s.Late != before.Late || s.GroupDays() != before.GroupDays() || !s.Ended.IsZero() {
				t.Errorf("%s: %d to come, %s of interest, late %d and not %d, ended %s", recount, len(s.Future), s.Accrued, s.Late, before.Late, s.Ended)
			}
		}
		if without := look(t, c, paid, "2026-09-30"); !without.Earned.Total().GreaterThan(now.Earned.Total()) {
			t.Error("nothing would have been added")
		}

		// What the insurer pays ends the loan, at no cost.
		end, err := c.Settle(died, date("2026-09-30"))
		if err != nil {
			t.Fatal(err)
		}
		same(t, "to end it", end.Total, now.Owed().Total().String())
		all := append(slices.Clone(died), pay("2026-08-01", "10000"), Event{Date: date("2026-09-30"), Kind: Close, Amount: end.Total.Sub(d("10000"))})
		over := look(t, c, all, "2026-10-15")
		if !over.Left.IsZero() || !over.Owed().Total().IsZero() || over.Ended.String() != "2026-09-30" || !over.Back.IsZero() {
			t.Errorf("%s: %s left, %s owed, ended %s", recount, over.Left, over.Owed().Total(), over.Ended)
		}
		allMoney(t, all, over)
		same(t, "too much comes back", look(t, c, append(slices.Clone(died), pay("2026-08-01", "90000")), "2026-08-01").Back, d("90000").Sub(now.Owed().Total()).String())

		// The family goes on with new terms: only then interest runs again.
		loan := c.Terms.Loan
		loan.Count = 6
		if _, err := c.State(append(slices.Clone(died), Event{Date: date("2026-06-01"), Kind: Change, New: &NewTerms{Loan: loan}}), date("2026-06-01")); err == nil {
			t.Error("new terms without what is due")
		}
		goes := append(slices.Clone(died), Event{Date: date("2026-06-01"), Kind: Change, New: &NewTerms{Loan: loan, Everything: true}})
		first, later := look(t, c, goes, "2026-06-01"), look(t, c, goes, "2026-08-20")
		same(t, "the new principal", first.Left, now.Owed().Total().String())
		same(t, "installments", first.Outlook().Count, "6")
		if !later.Earned.Interest.GreaterThan(first.Earned.Interest) || later.Late != 50 {
			t.Errorf("%s: with new terms %s of interest, late %d", recount, later.Earned.Interest, later.Late)
		}
	}
}

func TestIncomeOfABadLoan(t *testing.T) {
	c := sample(ByDay)
	events := []Event{pay("2026-02-15", "3000")}
	s := look(t, c, events, "2026-06-01")
	income, suspended := s.Income(90)
	paid := s.Dues[0].Paid.Interest
	same(t, "income", income.Interest, paid.String())
	same(t, "together", income.Interest.Add(suspended.Interest), s.Earned.Interest.String())
	if s.Late < 90 || !suspended.Interest.IsPositive() {
		t.Error(s.Late, suspended)
	}
	s = look(t, c, events, "2026-04-01")
	if income, suspended = s.Income(90); !suspended.Total().IsZero() || !income.Interest.Equal(s.Earned.Interest) {
		t.Error("not bad yet")
	}
}

// Criterion A14.4: shorter time or smaller installments, before the client
// says yes.
func TestOutlook(t *testing.T) {
	c := sample(ByDay)
	events := []Event{pay("2026-02-15", "3670.94")}
	before := look(t, c, events, "2026-03-01").Outlook()
	try := func(extra Extra) Outlook {
		e := pay("2026-03-01", "12000")
		e.Extra = extra
		return look(t, c, append(slices.Clone(events), e), "2026-03-01").Outlook()
	}
	sooner, smaller := try(ExtraLast), try(ExtraAll)
	same(t, "installments", before.Count, "11")
	same(t, "fewer", sooner.Count, "8")
	same(t, "the same", sooner.NextPay, before.NextPay.String())
	same(t, "as many", smaller.Count, "11")
	if !smaller.NextPay.LessThan(before.NextPay) || !sooner.Interest.LessThan(smaller.Interest) || !smaller.Interest.LessThan(before.Interest) {
		t.Error(before, sooner, smaller)
	}
	held := try(ExtraHold)
	same(t, "nothing saved", held.Interest, before.Interest.String())
}

func TestLoanRefuses(t *testing.T) {
	good := sample(ByDay)
	for name, change := range map[string]func(c *Contract){
		"no order":                func(c *Contract) { c.Order = nil },
		"an order without fees":   func(c *Contract) { c.Order = []Slot{{Kind: OfPenalty}, {Kind: OfInterest}, {Kind: OfPrincipal}} },
		"flat, but counted again": func(c *Contract) { c.Terms.Loan.Flat = true },
		"a penalty on nothing":    func(c *Contract) { c.Penalty.On = "" },
		"no place for extra":      func(c *Contract) { c.Extra = "" },
		"a rate below zero":       func(c *Contract) { c.Terms.Loan.Rate = d("-1") },
		"grace until the end":     func(c *Contract) { c.Terms.Loan.GracePrincipal = 12 },
		"balloon too large":       func(c *Contract) { c.Terms.Loan.Balloon = d("40000") },
		"two kinds of payment":    func(c *Contract) { c.Terms.Loan.Fixed, c.Terms.Loan.Step, c.Terms.Loan.StepEvery = d("9"), d("1"), 1 },
		"a part after the end":    func(c *Contract) { c.Terms.Loan.Later = []Movement{{date("2027-01-15"), d("1")}} },
	} {
		c := good
		change(&c)
		if _, err := c.State(nil, date("2026-03-01")); err == nil {
			t.Error(name)
		}
	}
	for name, e := range map[string]Event{
		"before the payout": pay("2026-01-14", "1"), "half a cent": pay("2026-02-01", "0.005"), "nothing": pay("2026-02-01", "0"),
		"too little to end": {Date: date("2026-02-01"), Kind: Close, Amount: d("40000")}, "unknown": {Date: date("2026-02-01"), Kind: "x"},
	} {
		if _, err := good.State([]Event{e}, date("2026-03-01")); err == nil {
			t.Error(name)
		}
	}
}

func BenchmarkLateLoan(b *testing.B) {
	c, on := sample(ByDay), date("2026-12-01")
	events := []Event{pay("2026-02-15", "3667.20"), pay("2026-04-02", "2000"), pay("2026-05-20", "6000.55")}
	for b.Loop() {
		if _, err := c.State(events, on); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSavingsDay(b *testing.B) {
	r := Rule{Bands: []Band{{Rate: d("7")}}, Basis: EachDay, Compounded: Monthly, Posted: Monthly, YearDays: 365, Rounding: Rounding{Decimals: 2}}
	e, balance := Begin(day.Date(date("2026-01-01"))), d("12345.67")
	for b.Loop() {
		e, _, _ = r.Day(e, balance)
	}
}

func BenchmarkLongOffer(b *testing.B) {
	terms := Terms{Loan: Loan{Principal: d("400000"), Rate: d("18"), Count: 600, Every: 1, Unit: Weeks, Paid: date("2026-01-31"), Decimals: 2}}
	for b.Loop() {
		if _, err := terms.Offer(); err != nil {
			b.Fatal(err)
		}
	}
}
