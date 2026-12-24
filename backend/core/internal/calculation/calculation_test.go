package calculation

import (
	"testing"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

func d(text string) decimal.Decimal { return decimal.RequireFromString(text) }

func date(text string) day.Date {
	d, err := day.Parse(text)
	if err != nil {
		panic(err)
	}
	return d
}

func TestSchedules(t *testing.T) {
	loan := Loan{Principal: d("40000"), Rate: d("18"), Count: 12, Every: 1, Unit: Months, Paid: date("2026-01-31"), EvenMonths: true, YearDays: 360, Decimals: 2}
	for name, x := range map[string]struct {
		change             func(l *Loan)
		first, last, whole string // payments, and all interest together
	}{
		// Criterion A14.2.
		"equal installments": {func(*Loan) {}, "3667.20", "3667.18", "4006.38"},
		// Interest 600.00 in the first month, then 50.00 less each month.
		"equal principal": {func(l *Loan) { l.EqualPrincipal = true }, "3933.33", "3383.37", "3900.00"},
		// 18% of 40,000 is 7,200; (40,000 + 7,200) / 12 = 3,933.33.
		"flat":                 {func(l *Loan) { l.Flat = true }, "3933.33", "3933.37", "7200.00"},
		"flat, equal parts":    {func(l *Loan) { l.Flat, l.EqualPrincipal = true, true }, "3933.33", "3933.37", "7200.00"},
		"without interest":     {func(l *Loan) { l.Rate = decimal.Zero }, "3333.33", "3333.37", "0.00"},
		"one payment":          {func(l *Loan) { l.Count, l.Every = 1, 12 }, "47200.00", "47200.00", "7200.00"},
		"rounded to whole ten": {func(l *Loan) { l.Multiple = d("10") }, "3670.00", "3633.49", "4003.49"},
		// 1,000 for 4 weeks at 36.5%: 7 days are 0.7%, 7.00 in the first week.
		"weeks, real days": {func(l *Loan) {
			*l = Loan{Principal: d("1000"), Rate: d("36.5"), Count: 4, Every: 1, Unit: Weeks, Paid: date("2026-03-02"), YearDays: 365, EqualPrincipal: true, Decimals: 2}
		}, "257.00", "251.75", "17.50"},
	} {
		l := loan
		x.change(&l)
		plan, err := Schedule(l)
		if err != nil {
			t.Fatal(name, err)
		}
		principal, interest := decimal.Zero, decimal.Zero
		for _, i := range plan {
			principal, interest = principal.Add(i.Principal), interest.Add(i.Interest)
		}
		first, last := plan[0].Total().StringFixed(2), plan[len(plan)-1].Total().StringFixed(2)
		if first != x.first || last != x.last || interest.StringFixed(2) != x.whole {
			t.Errorf("%s: first %s, last %s, interest %s; expected %s, %s, %s", name, first, last, interest.StringFixed(2), x.first, x.last, x.whole)
		}
		if !principal.Equal(l.Principal) || !plan[len(plan)-1].Left.IsZero() {
			t.Errorf("%s: %s paid back of %s", name, principal, l.Principal)
		}
	}
	plan, _ := Schedule(loan)
	if a, b := plan[0].Due.String(), plan[1].Due.String(); a != "2026-02-28" || b != "2026-03-31" {
		t.Errorf("due on %s and %s", a, b)
	}
}

func TestYearParts(t *testing.T) {
	for _, x := range []struct {
		from, to string
		days     int
		expected string
	}{
		{"2026-01-01", "2027-01-01", 0, "1"}, {"2024-01-01", "2025-01-01", 0, "1"}, {"2026-01-01", "2027-01-01", 360, "1.013888888888888888888889"},
		{"2026-01-01", "2026-03-15", 365, "0.2"},
	} {
		if got := YearPart(date(x.from), date(x.to), x.days); !got.Equal(d(x.expected)) {
			t.Errorf("%s to %s over %d: %s", x.from, x.to, x.days, got)
		}
	}
}

func TestSavingsInterest(t *testing.T) {
	year := Savings{Balance: d("10000"), Rate: d("7.3"), From: date("2026-01-01"), Until: date("2027-01-01"), YearDays: 365, Compounded: Monthly, Posted: Yearly, Decimals: 2}
	for name, x := range map[string]struct {
		change    func(s *Savings)
		count     int
		last, end string
	}{
		"no interest on interest": {func(s *Savings) { s.Compounded = Yearly }, 1, "730.00", "10730.00"},
		// (1 + 0.073 / 365) ^ 365 = 1.0757227
		"every day": {func(s *Savings) { s.Compounded = Daily }, 1, "757.23", "10757.23"},
		// 31 days are 0.62%: 62.00 in January.
		"one month": {func(s *Savings) { s.Until, s.Posted = date("2026-02-01"), Monthly }, 1, "62.00", "10062.00"},
		"with tax":  {func(s *Savings) { s.Compounded, s.Tax = Yearly, d("5") }, 1, "730.00", "10693.50"},
		"quarters":  {func(s *Savings) { s.Posted, s.Compounded = Quarterly, Quarterly }, 4, "", ""},
		"cut short": {func(s *Savings) { s.Until, s.Compounded = date("2026-01-11"), Yearly }, 1, "20.00", "10020.00"},
	} {
		s := year
		x.change(&s)
		list, err := Interest(s)
		if err != nil {
			t.Fatal(name, err)
		}
		last := list[len(list)-1]
		if len(list) != x.count || x.last != "" && (last.Interest.StringFixed(2) != x.last || last.Balance.StringFixed(2) != x.end) {
			t.Errorf("%s: %d postings, the last %s, balance %s", name, len(list), last.Interest.StringFixed(2), last.Balance.StringFixed(2))
		}
	}
}
