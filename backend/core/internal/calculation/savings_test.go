package calculation

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

// known reads results that testdata/*.py worked out apart from this program.
func known(t *testing.T, file string, into any) {
	t.Helper()
	text, err := os.ReadFile("testdata/" + file)
	if err == nil {
		err = json.Unmarshal(text, into)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, what string, got any, expected string) {
	t.Helper()
	text := fmt.Sprint(got)
	if g, is := got.(decimal.Decimal); is {
		if g.Equal(d(expected)) {
			return
		}
		text = g.String()
	}
	if text != expected {
		t.Errorf("%s: %s, expected %s", what, text, expected)
	}
}

func TestKnownStatements(t *testing.T) {
	var file struct {
		Statements []struct {
			Name             string
			Rule             Rule
			First, Until     day.Date
			Movements        []Movement
			Postings         []Posting
			Balance, Waiting string
		}
	}
	known(t, "known_savings.json", &file)
	if len(file.Statements) < 80 {
		t.Fatal("too few known results")
	}
	for _, x := range file.Statements {
		t.Run(x.Name, func(t *testing.T) {
			list, e, balance, err := Statement([]Version{{x.First, x.Rule}}, x.First, x.Until, x.Movements)
			if err != nil {
				t.Fatal(err)
			}
			same(t, "balance", balance, x.Balance)
			same(t, "waiting", e.Booked, x.Waiting)
			check := func(list []Posting) {
				t.Helper()
				if len(list) != len(x.Postings) {
					t.Fatalf("%d postings, expected %d", len(list), len(x.Postings))
				}
				for n, p := range x.Postings {
					on := p.Date.String()
					same(t, "posted on", list[n].Date, on)
					same(t, on+" interest", list[n].Interest, p.Interest.String())
					same(t, on+" overdraft", list[n].Overdraft, p.Overdraft.String())
					same(t, on+" balance", list[n].Balance, p.Balance.String())
					for i, tax := range p.Taxes {
						same(t, on+" tax", list[n].Taxes[i], tax.String())
					}
				}
			}
			check(list)

			// The day end takes one day after the other. Criterion A17.2: what
			// it books each day adds up to what is posted.
			e, balance, list = Begin(x.First), decimal.Zero, nil
			interest, overdraft := decimal.Zero, decimal.Zero
			for on := x.First; on.Before(x.Until); on = on.Add(1) {
				for _, m := range x.Movements {
					if m.Date == on {
						balance = balance.Add(m.Amount)
					}
				}
				var c Counted
				if e, c, err = x.Rule.Day(e, balance); err != nil {
					t.Fatal(err)
				}
				interest, overdraft = interest.Add(c.Interest), overdraft.Add(c.Overdraft)
				if c.Posting != nil {
					same(t, "all days", interest, c.Posting.Interest.String())
					same(t, "all days, overdraft", overdraft, c.Posting.Overdraft.String())
					interest, overdraft, balance, list = decimal.Zero, decimal.Zero, c.Posting.Balance, append(list, *c.Posting)
				}
			}
			same(t, "the days since", interest, x.Waiting)
			check(list)
		})
	}
}

func TestKnownDeposits(t *testing.T) {
	var file struct {
		Deposits []struct {
			Name                                  string
			Deposit                               Deposit
			Interest, Tax, AtTheEnd               string
			On                                    day.Date
			Early                                 Early
			Kept, Change, ChangeTax, Fee, PaidOut string
		}
		Recurring []struct {
			Name                   string
			Plan                   Recurring
			Paid                   []Movement
			On                     day.Date
			Missed                 Missed
			Late                   int
			Fees                   string
			End                    day.Date
			Interest, Tax, Balance string
		}
		Dividends []struct {
			Name       string
			Dividend   Dividend
			Holders    [][]Movement
			ShareDays  []int64
			Gross, Net []string
		}
	}
	known(t, "known_savings.json", &file)
	for _, x := range file.Deposits {
		t.Run(x.Name, func(t *testing.T) {
			e, err := x.Deposit.End(PayOut, 0, Months, x.Deposit.Rule, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			same(t, "interest", e.Interest, x.Interest)
			same(t, "tax", e.Tax, x.Tax)
			same(t, "at the end", e.PaidOut, x.AtTheEnd)
			c, err := x.Deposit.Close(x.On, x.Early)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range []struct {
				name string
				got  decimal.Decimal
				want string
			}{{"kept", c.Interest, x.Kept}, {"change", c.Change, x.Change}, {"tax of the change", c.Tax, x.ChangeTax}, {"fee", c.Fee, x.Fee}, {"paid out", c.PaidOut, x.PaidOut}} {
				same(t, v.name, v.got, v.want)
			}
		})
	}
	for _, x := range file.Recurring {
		t.Run(x.Name, func(t *testing.T) {
			s, err := x.Plan.Look(x.Paid, x.On, x.Missed)
			if err != nil {
				t.Fatal(err)
			}
			same(t, "late", s.Late, fmt.Sprint(x.Late))
			same(t, "fees", s.Fees, x.Fees)
			same(t, "end", s.Until, x.End.String())
			list, err := s.Grow(x.Plan.First, x.Paid, s.Until)
			if err != nil {
				t.Fatal(err)
			}
			all := Correction(nil, list)
			same(t, "interest", all.Interest, x.Interest)
			same(t, "tax", all.Tax, x.Tax)
			same(t, "balance", list[len(list)-1].Balance, x.Balance)
		})
	}
	for _, x := range file.Dividends {
		t.Run(x.Name, func(t *testing.T) {
			held := make([]int64, len(x.Holders))
			for n, h := range x.Holders {
				var err error
				if held[n], err = x.Dividend.ShareDays(h); err != nil {
					t.Fatal(err)
				}
			}
			if !slices.Equal(held, x.ShareDays) {
				t.Fatalf("held %v, expected %v", held, x.ShareDays)
			}
			list, err := x.Dividend.Pay(held)
			if err != nil {
				t.Fatal(err)
			}
			all := decimal.Zero
			for n, p := range list {
				same(t, "gross", p.Gross, x.Gross[n])
				same(t, "net", p.Net, x.Net[n])
				all = all.Add(p.Gross)
			}
			if x.Dividend.Pool.IsPositive() {
				same(t, "the pool", all, x.Dividend.Pool.String())
			}
		})
	}
}

// Results worked out by hand.
func TestSavingsByHand(t *testing.T) {
	rule := Rule{Bands: []Band{{Rate: d("7.3")}}, Basis: EachDay, Compounded: Monthly, Posted: Monthly, YearDays: 365, Taxes: []decimal.Decimal{d("5")}, Rounding: Rounding{Decimals: 2}}
	// 10,000.00 at 7.3% earn 2.00 a day: January 62.00, and 5% tax is 3.10.
	in := []Movement{{date("2026-01-01"), d("10000")}}
	list, _, _, err := Statement([]Version{{date("2026-01-01"), rule}}, date("2026-01-01"), date("2026-02-01"), in)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "January", list[0].Interest, "62.00")
	same(t, "tax", list[0].Tax, "3.10")

	// The rate rises to 14.6% on the 11th: 10 days of 2.00 and 21 of 4.00.
	higher := rule
	higher.Bands = []Band{{Rate: d("14.6")}}
	list, _, _, _ = Statement([]Version{{date("2026-01-01"), rule}, {date("2026-01-11"), higher}}, date("2026-01-01"), date("2026-02-01"), in)
	same(t, "a new rate", list[0].Interest, "104.00")

	// Each day has 0.005 of interest. 0.01 + 0.00 + 0.01 ... make 0.05 in ten
	// days, and never 0.10.
	small := rule
	small.Taxes = nil
	e, all := Begin(date("2026-01-01")), decimal.Zero
	for range 10 {
		var c Counted
		e, c, _ = small.Day(e, d("25"))
		all = all.Add(c.Interest)
	}
	same(t, "ten small days", all, "0.05")

	// 5,000.00 of January were entered in March: 31 days of 1.00 and then
	// interest on that interest. What was posted stays and the difference
	// is posted now.
	small.Posted, small.Compounded = Monthly, Monthly
	versions := []Version{{date("2026-01-01"), small}}
	posted, _, had, _ := Statement(versions, date("2026-01-01"), date("2026-03-01"), in)
	onTime := append(slices.Clone(in), Movement{date("2026-01-01"), d("5000")})
	late := []Movement{onTime[1], onTime[0]}
	right, _, has, _ := Statement(versions, date("2026-01-01"), date("2026-03-01"), late)
	again, _, _, _ := Statement(versions, date("2026-01-01"), date("2026-03-01"), onTime)
	for n := range right {
		same(t, "the order of entry", right[n].Interest, again[n].Interest.String())
	}
	// January 31.00; February 5,031.00 x 7.3% x 28 / 365 = 28.17 of 84.52, the other part is 56.35.
	c := Correction(posted, right)
	same(t, "correction", c.Interest, "59.17")
	same(t, "balance", has.Sub(had), "5059.17")

	for _, x := range []struct {
		m    Money
		want string
	}{
		{Money{Balance: d("1000"), Holds: d("150"), Least: d("100"), Locked: d("200")}, "550"},
		{Money{Balance: d("1000"), Holds: d("950"), Least: d("100")}, "0"},
		{Money{Balance: d("-300"), Holds: d("50"), Overdraft: d("1000")}, "650"},
		{Money{Balance: d("80.25"), Overdraft: d("20")}, "100.25"},
	} {
		same(t, "usable", x.m.Usable(), x.want)
	}
}

func TestEndOfADeposit(t *testing.T) {
	rule := Rule{Bands: []Band{{Rate: d("7.3")}}, Basis: EachDay, Compounded: AtTheEnd, Posted: AtTheEnd, YearDays: 365, Taxes: []decimal.Decimal{d("10")}, Rounding: Rounding{Decimals: 2}}
	// 100 days of 2.00, less 10% tax. It ends on Saturday, 11 April 2026.
	deposit := Deposit{Amount: d("10000"), From: date("2026-01-01"), Until: date("2026-04-11"), Rule: rule}
	monday := func(on day.Date) day.Date {
		for on.Weekday() == 0 || on.Weekday() == 6 {
			on = on.Add(1)
		}
		return on
	}
	for _, x := range []struct {
		how               Renewal
		earnsOn           bool
		interest, paid    string
		renewed, from, to string
	}{
		{PayOut, false, "200", "10180", "", "", ""},
		{PayOut, true, "204", "10183.60", "", "", ""},
		{RenewAmount, false, "200", "180", "10000", "2026-04-13", "2026-07-13"},
		{RenewAll, false, "200", "0", "10180", "2026-04-13", "2026-07-13"},
	} {
		e, err := deposit.End(x.how, 3, Months, rule, monday, x.earnsOn)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "on", e.On, "2026-04-13")
		same(t, "interest", e.Interest, x.interest)
		same(t, "paid out", e.PaidOut, x.paid)
		if (e.Next != nil) != (x.renewed != "") {
			t.Fatal(x.how, "renewed", e.Next)
		}
		if e.Next != nil {
			same(t, "renewed", e.Next.Amount, x.renewed)
			same(t, "from", e.Next.From, x.from)
			same(t, "until", e.Next.Until, x.to)
		}
	}
	// 4,000.00 leave after 50 days at 3.65%: 0.40 a day, 20.00, less 2.00 tax.
	c, rest, err := deposit.Take(date("2026-02-20"), d("4000"), d("1000"), Early{Less: d("3.65")})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "part", c.PaidOut, "4018")
	same(t, "rest", rest.Amount, "6000")
	// 100 days of 1.20 on the rest.
	e, _ := rest.End(PayOut, 0, Months, rule, nil, false)
	same(t, "end of the rest", e.PaidOut, "6108")

	if _, _, err := deposit.Take(date("2026-02-20"), d("9500"), d("1000"), Early{}); err == nil {
		t.Error("the rest is too small")
	}
	if _, err := deposit.Close(date("2026-04-11"), Early{}); err == nil {
		t.Error("this is not early")
	}
}

// What was posted is divided between a part and the rest without a cent lost.
func TestPartOfAPostedDeposit(t *testing.T) {
	rule := Rule{Bands: []Band{{Rate: d("8.37")}}, Basis: EachDay, Compounded: Monthly, Posted: Monthly, YearDays: 365, Taxes: []decimal.Decimal{d("5")}, Rounding: Rounding{Decimals: 2}}
	deposit := Deposit{Amount: d("10000.01"), From: date("2026-01-15"), Until: date("2027-01-15"), Rule: rule}
	on := date("2026-08-15")
	_, all, _ := deposit.posted(on)
	for _, amount := range []string{"0.01", "3333.33", "4711.17"} {
		c, rest, err := deposit.Take(on, d(amount), decimal.Zero, Early{})
		if err != nil {
			t.Fatal(err)
		}
		_, left, _ := rest.posted(on)
		same(t, amount, c.PaidOut.Sub(c.Change).Add(c.Tax).Add(left), all.String())
	}
}

func TestExactRounding(t *testing.T) {
	for _, x := range []struct {
		a, b     string
		up, even string
	}{
		// 10% of 0.60 for one month is exactly 0.005.
		{"6", "1200", "0.01", "0"}, {"18", "1200", "0.02", "0.02"}, {"-6", "1200", "-0.01", "0"}, {"7", "-1200", "-0.01", "-0.01"}, {"1", "3", "0.33", "0.33"}, {"2", "3", "0.67", "0.67"},
	} {
		same(t, x.a, Rounding{Decimals: 2}.Divide(d(x.a), d(x.b)), x.up)
		same(t, x.a+" even", Rounding{Decimals: 2, HalfEven: true}.Divide(d(x.a), d(x.b)), x.even)
	}
	parts, err := Rounding{Decimals: 2}.Share(d("100"), []decimal.Decimal{d("1"), d("1"), d("1")})
	if err != nil || parts[0].String() != "33.34" || parts[1].String() != "33.33" || parts[2].String() != "33.33" {
		t.Error(parts, err)
	}
}

func TestSavingsRefuses(t *testing.T) {
	good := Rule{Bands: []Band{{Rate: d("5")}}, Basis: EachDay, Compounded: Monthly, Posted: Monthly, YearDays: 365, Rounding: Rounding{Decimals: 2}}
	for name, change := range map[string]func(r *Rule){
		"no band":            func(r *Rule) { r.Bands = nil },
		"a gap at the start": func(r *Rule) { r.Bands = []Band{{From: d("10"), Rate: d("5")}} },
		"bands not in order": func(r *Rule) {
			r.Bands = []Band{{Rate: d("5")}, {From: d("9"), Rate: d("5")}, {From: d("9"), Rate: d("6")}}
		},
		"below zero": func(r *Rule) { r.Bands = []Band{{Rate: d("-1")}} },
		"364 days":   func(r *Rule) { r.YearDays = 364 },
		"no basis":   func(r *Rule) { r.Basis = "" },
		"no posting": func(r *Rule) { r.Posted = "weekly" },
	} {
		r := good
		change(&r)
		if _, _, err := r.Day(Begin(date("2026-01-01")), d("1")); err == nil {
			t.Error(name)
		}
	}
	early := []Movement{{date("2025-12-31"), d("1")}}
	if _, _, _, err := Statement([]Version{{date("2026-01-01"), good}}, date("2026-01-01"), date("2026-02-01"), early); err == nil {
		t.Error("money before the first day")
	}
}
