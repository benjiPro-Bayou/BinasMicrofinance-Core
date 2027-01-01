package calculation

import (
	"fmt"
	"slices"
	"testing"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// The examples of the European Commission for its rate of the true cost:
// "Mortgage Credit Directive: calculation of the annual percentage rate of
// charge, examples",
// https://commission.europa.eu/system/files/2016-11/aprc-examples-calculation_en.pdf
// They pay the exact installment and not one in whole cents, so the rate may
// differ in the fifth decimal.
func TestExamplesOfTheEuropeanCommission(t *testing.T) {
	start := Terms{Loan: Loan{Principal: d("200000"), Rate: d("6"), Count: 240, Every: 1, Unit: Months, Paid: date("2015-01-01"), EvenMonths: true, YearDays: 360, Decimals: 2},
		Fees: []Fee{{Name: "Costs", When: AtPayout, Of: NothingElse, Amount: d("4000"), How: PaidApart}}}
	for name, x := range map[string]struct {
		change      func(x *Terms)
		count       int
		first, last string // the last one but one, because the last takes the difference
		rate        string
	}{
		"1, equal installments": {func(*Terms) {}, 240, "1432.86", "1432.86", "6.434412"},
		"4, an insurance": {func(x *Terms) {
			x.Fees = append(x.Fees, Fee{When: EachInstallment, Of: NothingElse, Amount: d("166.67")})
		}, 240, "1599.53", "1599.53", "7.946625"},
		"5, added to the loan": {func(x *Terms) {
			x.Fees = append(x.Fees, Fee{When: AtPayout, Of: Amount, Percent: d("4"), How: AddedToLoan})
		}, 240, "1490.18", "1490.18", "6.961575"},
		"7, balloon after 15 years": {func(x *Terms) { x.Loan.Count, x.Loan.Fixed = 180, d("1199.10") }, 180, "1199.10", "1199.10", "6.409523"},
		"8, only interest":          {func(x *Terms) { x.Loan.Rate, x.Loan.GracePrincipal = d("7"), 239 }, 240, "1166.67", "1166.67", "7.430479"},
		"9, 3 percent more":         {func(x *Terms) { x.Loan.Step, x.Loan.StepEvery = d("3"), 12 }, 240, "1130.33", "1982.05", "6.406400"},
		"10, 3 percent less":        {func(x *Terms) { x.Loan.Step, x.Loan.StepEvery = d("-3"), 12 }, 240, "1778.58", "997.09", "6.468360"},
		"11, 1,500 a month":         {func(x *Terms) { x.Loan.Fixed = d("1500") }, 221, "1500", "1500", "6.452756"},
		"12, 900 and interest":      {func(x *Terms) { x.Loan.Fixed, x.Loan.EqualPrincipal = d("900"), true }, 223, "1900", "905.50", "6.492533"},
		"13, equal principal":       {func(x *Terms) { x.Loan.EqualPrincipal = true }, 240, "1833.33", "841.67", "6.476009"},
		"20, two years at 5":        {func(x *Terms) { x.Loan.Rate, x.Loan.Rates = d("5"), []RateChange{{date("2017-01-01"), d("6")}} }, 240, "1319.91", "1423.41", "6.190654"},
	} {
		terms := start
		terms.Fees = slices.Clone(start.Fees)
		x.change(&terms)
		o, err := terms.Offer()
		if err != nil {
			t.Fatal(name, err)
		}
		if len(o.Plan) != x.count {
			t.Errorf("%s: %d installments", name, len(o.Plan))
		}
		same(t, name+" first", o.Plan[0].Total(), x.first)
		same(t, name+" last", o.Plan[len(o.Plan)-2].Total(), x.last)
		if o.Effective.Sub(d(x.rate)).Abs().GreaterThan(d("0.0001")) {
			t.Errorf("%s: %s%%, expected %s%%", name, o.Effective, x.rate)
		}
	}
}

// The examples of the ISDA for actual/actual: 10,000.00 at 10%.
func TestRealLengthOfAYear(t *testing.T) {
	for _, x := range [][3]string{
		{"1999-02-01", "1999-07-01", "410.96"}, {"1999-07-01", "2000-07-01", "1001.38"}, {"2002-08-15", "2003-07-15", "915.07"},
		{"2000-01-30", "2000-06-30", "415.30"}, {"1999-07-30", "2000-01-30", "503.89"}, {"1999-11-30", "2000-04-30", "415.54"},
	} {
		plan, err := Schedule(Loan{Principal: d("10000"), Rate: d("10"), Paid: date(x[0]), Unit: Days, Dates: []DueDate{{date(x[1]), date(x[1])}}, Decimals: 2})
		if err != nil {
			t.Fatal(err)
		}
		same(t, x[0]+" to "+x[1], plan[0].Interest, x[2])
	}
}

func dates(t *testing.T, what string, x Dating, expected ...string) {
	t.Helper()
	list, err := x.Dates()
	if err != nil {
		t.Fatal(what, err)
	}
	got := make([]string, len(list))
	for n, v := range list {
		got[n] = v.Due.String()
	}
	if !slices.Equal(got, expected) {
		t.Errorf("%s: %v, expected %v", what, got, expected)
	}
}

// From a calendar of 2026, where 1 January is a Thursday.
func TestDueDates(t *testing.T) {
	start := Dating{Paid: date("2026-01-31"), Count: 4, Every: 1, Unit: Months}
	with := func(change func(x *Dating)) Dating { x := start; change(&x); return x }
	dates(t, "the day of the payout", start, "2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31")
	dates(t, "the first day", with(func(x *Dating) { x.First = date("2026-02-10") }), "2026-02-10", "2026-03-10", "2026-04-10", "2026-05-10")
	dates(t, "always the 5th", with(func(x *Dating) { x.OnDay = 5 }), "2026-03-05", "2026-04-05", "2026-05-05", "2026-06-05")
	dates(t, "always the last", with(func(x *Dating) { x.OnDay, x.First = 31, date("2026-02-28") }), "2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31")
	dates(t, "a meeting every two weeks on Tuesday", with(func(x *Dating) { x.Every, x.Unit, x.OnWeekday = 2, Weeks, 2 }), "2026-02-17", "2026-03-03", "2026-03-17", "2026-03-31")
	dates(t, "the second Monday", with(func(x *Dating) { x.Week, x.OnWeekday = 2, 1 }), "2026-03-09", "2026-04-13", "2026-05-11", "2026-06-08")
	dates(t, "the last Friday", with(func(x *Dating) { x.Week, x.OnWeekday, x.First = 5, 5, date("2026-02-27") }), "2026-02-27", "2026-03-27", "2026-04-24", "2026-05-29")
	dates(t, "harvests", with(func(x *Dating) { x.Seasons = []YearDay{{6, 15}, {12, 20}} }), "2026-06-15", "2026-12-20", "2027-06-15", "2027-12-20")

	weekend := func(step int) Move {
		return func(on day.Date) (day.Date, bool, error) {
			for on.Weekday() == 0 || on.Weekday() == 6 {
				on = on.Add(step)
			}
			return on, false, nil
		}
	}
	// 28 February is a Saturday, 31 May a Sunday.
	dates(t, "the next working day", with(func(x *Dating) { x.Move = weekend(1) }), "2026-03-02", "2026-03-31", "2026-04-30", "2026-06-01")
	dates(t, "the working day before", with(func(x *Dating) { x.Move = weekend(-1) }), "2026-02-27", "2026-03-31", "2026-04-30", "2026-05-29")
	april := func(on day.Date) (day.Date, bool, error) { return on, on.String() == "2026-04-30", nil }
	dates(t, "together with the next one", with(func(x *Dating) { x.Move = april }), "2026-02-28", "2026-03-31", "2026-05-31", "2026-05-31")

	for name, x := range map[string]Dating{
		"a first day that is no Tuesday": with(func(x *Dating) { x.Unit, x.OnWeekday, x.First = Weeks, 2, date("2026-02-11") }),
		"a day of the month in weeks":    with(func(x *Dating) { x.Unit, x.OnDay = Weeks, 5 }),
		"before the payout":              with(func(x *Dating) { x.First = date("2026-01-31") }),
		"no count":                       with(func(x *Dating) { x.Count = 0 }),
	} {
		if _, err := x.Dates(); err == nil {
			t.Error(name)
		}
	}
}

// Criterion A14.3. 1,000.00 at 36.5% cost 1.00 a day.
func TestInterestOfAMovedDate(t *testing.T) {
	list := []DueDate{{date("2026-02-28"), date("2026-03-02")}, {date("2026-03-31"), date("2026-03-31")}}
	loan := Loan{Principal: d("1000"), Rate: d("36.5"), Unit: Months, Paid: date("2026-01-31"), Dates: list, GracePrincipal: 1, YearDays: 365, Decimals: 2}
	for name, x := range map[string]struct {
		change        func(l *Loan)
		first, second string
	}{
		"to the real day":   {func(*Loan) {}, "30", "29"},
		"to the agreed day": {func(l *Loan) { l.NominalInterest = true }, "28", "31"},
		"months of 30 days": {func(l *Loan) { l.EvenMonths, l.YearDays, l.Rate = true, 360, d("36") }, "30", "30"},
		"a year of 360":     {func(l *Loan) { l.YearDays, l.Rate = 360, d("36") }, "30", "29"},
	} {
		l := loan
		x.change(&l)
		plan, err := Schedule(l)
		if err != nil {
			t.Fatal(err)
		}
		same(t, name, plan[0].Interest, x.first)
		same(t, name+", second", plan[1].Interest, x.second)
	}
}

// Interest that waits without interest on it has no short formula, so the
// result is checked: all installments are equal and nothing is left.
func TestWaitingInterest(t *testing.T) {
	loan := Loan{Principal: d("40000"), Rate: d("60"), Count: 12, Every: 1, Unit: Months, Paid: date("2026-01-31"), GracePrincipal: 7, GraceInterest: 7, EvenMonths: true, YearDays: 360, Decimals: 2}
	plan, err := Schedule(loan)
	if err != nil {
		t.Fatal(err)
	}
	// Seven months wait: 7 x 2,000.00, more than the first installment pays.
	same(t, "installments", len(plan), "5")
	interest := decimal.Zero
	for n, i := range plan {
		if n < 4 {
			same(t, fmt.Sprint(i.Number), i.Total(), plan[0].Total().String())
		}
		interest = interest.Add(i.Interest)
	}
	if off := plan[4].Total().Sub(plan[0].Total()).Abs(); off.GreaterThan(d("0.03")) {
		t.Error("the last one differs by", off)
	}
	same(t, "nothing left", plan[4].Left, "0")
	if !plan[0].Principal.IsZero() || !interest.GreaterThan(d("16000")) {
		t.Error(plan)
	}

	// One payment at the end: 1,000.00 for a year at 1% a month.
	end := Loan{Principal: d("1000"), Rate: d("12"), Count: 12, Every: 1, Unit: Months, Paid: date("2026-01-01"), AtTheEnd: true, EvenMonths: true, YearDays: 360, Decimals: 2}
	plan, _ = Schedule(end)
	same(t, "one payment", len(plan), "1")
	same(t, "simple", plan[0].Total(), "1120")
	end.Compound = true
	plan, _ = Schedule(end) // 1.01 ^ 12 = 1.12682503
	if off := plan[0].Total().Sub(d("1126.83")).Abs(); off.GreaterThan(d("0.05")) {
		t.Error("compound", plan[0].Total())
	}
}

// Criterion A14.7.
func TestOffer(t *testing.T) {
	terms := Terms{Loan: Loan{Principal: d("10000"), Rate: d("12"), Count: 10, Every: 1, Unit: Months, Paid: date("2026-01-15"), EqualPrincipal: true, EvenMonths: true, YearDays: 360, Decimals: 2},
		Fees: []Fee{
			{Name: "Service", When: AtPayout, Of: Amount, Percent: d("2"), How: TakenFromLoan, Taxes: []decimal.Decimal{d("15")}}, // 200.00 and 30.00
			{Name: "Form", When: AtApproval, Of: NothingElse, Amount: d("50"), How: PaidApart},
			{Name: "Advice", When: AtApproval, Of: Amount, Percent: d("0.1"), Least: d("25"), How: PaidApart, Optional: true}, // 10.00, so 25.00
			{Name: "Insurance", When: EachInstallment, Of: WhatIsLeft, Percent: d("0.1")},                                     // 10, 9 ... 1: 55.00
		},
		InterestTaxes:   []decimal.Decimal{d("5")},
		SecurityPercent: d("10"),
	}
	o, err := terms.Offer()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		name string
		got  decimal.Decimal
		want string
	}{
		// Interest 100, 90 ... 10 is 550.00, its tax 27.50.
		{"interest", o.Interest, "550"}, {"fees", o.Fees, "305"}, {"tax", o.Tax, "57.50"}, {"cost", o.Cost, "912.50"}, {"optional", o.Optional, "25"},
		{"payout", o.Payout, "8770"}, {"apart", o.Apart, "75"}, {"security", o.Security, "1000"}, {"repaid", o.Repaid, "10632.50"}, {"first", o.Plan[0].Total(), "1115"},
	} {
		same(t, x.name, x.got, x.want)
	}
	// The same flows, written down by hand: 8,770.00 less 50.00 come in, then
	// 1,115.00 falls by 11.50 each month, and the security comes back.
	flows := []Movement{{date("2026-01-15"), d("8720")}, {date("2026-11-15"), d("1000")}}
	for n := range 10 {
		flows = append(flows, Movement{After(date("2026-01-15"), n+1, Months), d("11.5").Mul(whole(n)).Sub(d("1115"))})
	}
	rate, effective, _ := TrueCost(flows, 1, Months)
	same(t, "rate", o.Rate, rate.String())
	same(t, "effective", o.Effective, effective.String())

	terms.Fees = []Fee{{Name: "Insurance", When: AtPayout, Of: Amount, Percent: d("4"), How: AddedToLoan, Taxes: []decimal.Decimal{d("25")}}}
	terms.SecurityPercent = decimal.Zero
	if o, err = terms.Offer(); err != nil {
		t.Fatal(err)
	}
	same(t, "added to the loan", o.Principal, "10500")
	same(t, "all of it comes", o.Payout, "10000")
	same(t, "cost", o.Cost, "1106.40") // interest 577.50, tax on each part of it 28.90, and 500.00

	terms.Loan.Down = d("2500") // 10,500.00 less 2,500.00
	if o, err = terms.Offer(); err != nil {
		t.Fatal(err)
	}
	same(t, "down payment", o.Plan[0].Total(), "2500")
	same(t, "then", o.Plan[1].Principal, "800")
	// A down payment without interest costs nothing: the client has 7,500.00 at
	// 12% in the end, as without it.
	plain := Terms{Loan: terms.Loan}
	if o, err = plain.Offer(); err != nil {
		t.Fatal(err)
	}
	same(t, "the rate does not change", o.Rate.Round(2), "12")
	terms.Fees[0].Optional = true
	if _, err := terms.Offer(); err == nil {
		t.Error("an optional fee in the loan")
	}
}

func TestCapacity(t *testing.T) {
	terms := Terms{Loan: Loan{Rate: d("18"), Count: 12, Every: 1, Unit: Months, Paid: date("2026-01-31"), EvenMonths: true, YearDays: 360, Decimals: 2}}
	// Half of 10,000 - 6,000 - 1,000 is 1,500.00 a month. Twelve
	// payments at 1.5% are worth 10.907505 times that: 16,361.26.
	means := Means{Income: d("10000"), Expenses: d("6000"), OtherLoans: d("1000"), ShareOfFree: d("50"), Step: d("100")}
	for name, x := range map[string]struct {
		change       func(m *Means, t *Terms)
		room, amount string
	}{
		"by income":                  {func(*Means, *Terms) {}, "1500", "16300"},
		"a fifth of the income":      {func(m *Means, _ *Terms) { m.ShareOfIncome = d("20") }, "1000", "10900"},
		"by security":                {func(m *Means, _ *Terms) { m.Security, m.SecurityShare = d("20000"), d("70.6") }, "1500", "14100"},
		"by the product":             {func(m *Means, _ *Terms) { m.Most = d("9999") }, "1500", "9900"},
		"nothing left":               {func(m *Means, _ *Terms) { m.Expenses = d("9500") }, "0", "0"},
		"a quarter has three months": {func(_ *Means, x *Terms) { x.Loan.Every, x.Loan.Count, x.Loan.Rate = 3, 4, decimal.Zero }, "1500", "18000"},
		// 1% of 16,000 is 160.00 more each month, so 1,500 / (1/10.907505 + 0.01) = 14,752.28.
		"with an insurance": {func(_ *Means, x *Terms) {
			x.Fees = []Fee{{When: EachInstallment, Of: Amount, Percent: d("1")}}
		}, "1500", "14700"},
	} {
		m, terms := means, terms
		x.change(&m, &terms)
		c, err := terms.Capacity(m)
		if err != nil {
			t.Fatal(name, err)
		}
		same(t, name+" room", c.Room, x.room)
		same(t, name, c.Amount, x.amount)
	}
}

func TestFloatingAndIndex(t *testing.T) {
	base := []RateChange{{date("2026-01-01"), d("7")}, {date("2026-07-01"), d("12")}, {date("2027-01-01"), d("2")}}
	list := Floating(base, d("5.5"), d("10"), d("16"))
	for n, want := range []string{"12.5", "16", "10"} {
		same(t, "rate", list[n].Rate, want)
	}
	plan := []Installment{{Number: 1, Principal: d("100"), Interest: d("10"), Left: d("200")}, {Number: 2, Principal: d("100"), Interest: d("6.67"), Left: d("100")}, {Number: 3, Principal: d("100"), Interest: d("3.33")}}
	values := []decimal.Decimal{d("102"), d("99"), d("105.5")}
	for _, x := range []struct {
		floor bool
		want  [3]string
	}{{false, [3]string{"112.20", "105.60", "109.01"}}, {true, [3]string{"112.20", "106.67", "109.01"}}} {
		out, err := Indexed(plan, d("100"), values, x.floor, Rounding{Decimals: 2})
		if err != nil {
			t.Fatal(err)
		}
		for n, want := range x.want {
			same(t, "index", out[n].Total(), want)
		}
	}
	same(t, "left", plan[0].Left, "200")
}

// 1,000.00 at 36.5% cost 1.00 a day.
func TestCreditLine(t *testing.T) {
	line := CreditLine{Limit: d("5000"), LeastPercent: d("10"), Least: d("50"), Days: 15,
		Rule: Rule{Bands: []Band{{Rate: d("36.5")}}, Basis: EachDay, Compounded: Monthly, Posted: Monthly, Calendar: true, YearDays: 365, Rounding: Rounding{Decimals: 2}}}
	moves := []Movement{{date("2026-01-01"), d("3000")}, {date("2026-02-11"), d("-1000")}, {date("2026-02-20"), d("-143")}}
	bills, _, used, free, err := line.Bills(date("2026-01-01"), date("2026-03-11"), moves)
	if err != nil {
		t.Fatal(err)
	}
	// January: 31 x 3.00 = 93.00, and 10% of 3,000.00.
	same(t, "January", bills[0].Interest, "93")
	same(t, "smallest payment", bills[0].Smallest, "393")
	same(t, "to pay until", bills[0].Due, "2026-02-16")
	// February: 10 days of 3.093, 9 of 2.093 and 9 of 1.95 = 67.317.
	same(t, "February", bills[1].Interest, "67.32")
	same(t, "used", bills[1].Used, "2017.32")
	same(t, "nothing late", bills[1].Late, "0")
	same(t, "smallest payment", bills[1].Smallest, "262.32")
	same(t, "used now", used, "2017.32")
	same(t, "free", free, "2982.68")

	// Only 100.00 came back, so 293.00 of the bill are late.
	bills, _, _, _, _ = line.Bills(date("2026-01-01"), date("2026-03-11"), []Movement{moves[0], {date("2026-02-11"), d("-100")}})
	same(t, "late", bills[1].Late, "293")
	// A small debt is paid in whole: 30.00 and 0.93.
	bills, _, _, _, _ = line.Bills(date("2026-01-01"), date("2026-02-01"), []Movement{{date("2026-01-01"), d("30")}})
	same(t, "all of it", bills[0].Smallest, "30.93")
	// Above the limit by 93.00 + 4.65 tax, more than ten percent of it.
	line.LeastPercent, line.Rule.Taxes = d("1"), []decimal.Decimal{d("5")}
	bills, _, used, free, _ = line.Bills(date("2026-01-01"), date("2026-02-01"), []Movement{{date("2026-01-01"), d("5000")}})
	same(t, "with tax", used, "5162.75") // 155.00 and 7.75
	same(t, "above the limit", bills[0].Smallest, "325.50")
	same(t, "nothing free", free, "0")
}

func TestRisk(t *testing.T) {
	groups := []Group{{"Pass", 0, d("1")}, {"Special mention", 30, d("3")}, {"Substandard", 90, d("20")}, {"Doubtful", 180, d("50")}, {"Loss", 360, d("100")}}
	for late, want := range map[int]string{0: "Pass", 29: "Pass", 30: "Special mention", 179: "Substandard", 180: "Doubtful", 5000: "Loss"} {
		if g, err := GroupOf(groups, late); err != nil || g.Name != want {
			t.Errorf("%d days: %s, expected %s", late, g.Name, want)
		}
	}
	for _, x := range [][]string{{"10000", "0", "0", "2000"}, {"10000", "8000", "50", "1200"}, {"10000", "30000", "50", "0"}, {"333.33", "0", "0", "66.67"}} {
		same(t, "provision", groups[2].Provision(d(x[0]), d(x[1]), d(x[2]), Rounding{Decimals: 2}), x[3])
	}
	loans := []Exposure{{d("5000"), 0}, {d("3000"), 31}, {d("1500"), 30}, {d("500"), 95}}
	for days, want := range map[int][2]string{0: {"5000", "50"}, 30: {"3500", "35"}, 90: {"500", "5"}} {
		amount, percent := AtRisk(loans, days)
		same(t, "at risk", amount, want[0])
		same(t, "percent", percent, want[1])
	}
	stages := Stages{30, 90}
	for want, got := range map[string]int{"1": stages.Of(29, false, false), "2": stages.Of(30, false, false), "2 ": stages.Of(0, true, false), "3": stages.Of(90, false, false), "3 ": stages.Of(0, false, true)} {
		if fmt.Sprint(got) != want[:1] {
			t.Error("stage", got, want)
		}
	}
	// 10% fail each year, 40% is lost, and 25% interest divides by 1.25 a year.
	loss := Loss{Default: []decimal.Decimal{d("10")}, Given: d("40"), Rate: d("25")}
	left := []decimal.Decimal{d("10000"), d("5000")}
	for stage, want := range map[int]string{
		1: "320",   // 10,000 x 10% x 40% / 1.25
		2: "435.2", // and 5,000 x 90% x 10% x 40% / 1.5625 = 115.20
		3: "4000",
	} {
		got, err := loss.Expected(stage, left, Rounding{Decimals: 2})
		if err != nil {
			t.Fatal(err)
		}
		same(t, fmt.Sprint("stage ", stage), got, want)
	}
}

func TestSpread(t *testing.T) {
	from, until, all := date("2026-01-15"), date("2027-01-15"), decimal.Zero
	was := decimal.Zero
	for on := from; !until.Add(3).Before(on); on = on.Add(1) {
		is, err := Spread(d("100"), from, until, on, Rounding{Decimals: 2})
		if err != nil {
			t.Fatal(err)
		}
		all, was = all.Add(is.Sub(was)), is
		switch on.String() {
		case "2026-01-16":
			same(t, "one day", is, "0.27")
		case "2026-03-29": // 73 of 365 days
			same(t, "a fifth", is, "20")
		}
	}
	same(t, "all days", all, "100")
}
