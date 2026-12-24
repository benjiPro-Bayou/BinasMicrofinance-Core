package day

import "testing"

func date(t *testing.T, text string) Date {
	d, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMonthsAndYears(t *testing.T) {
	for _, c := range []struct {
		from   string
		months int
		want   string
	}{{"2026-01-31", 1, "2026-02-28"}, {"2028-01-31", 1, "2028-02-29"}, {"2026-12-24", 1, "2027-01-24"}, {"2026-03-31", -1, "2026-02-28"}, {"2026-08-31", 36, "2029-08-31"}} {
		if got := date(t, c.from).AddMonths(c.months).String(); got != c.want {
			t.Errorf("%s and %d months: %s", c.from, c.months, got)
		}
	}
	for _, c := range []struct {
		born, today string
		want        int
	}{{"2008-12-24", "2026-12-24", 18}, {"2008-12-25", "2026-12-24", 17}, {"2008-02-29", "2026-02-28", 17}, {"2008-02-29", "2026-03-01", 18}} {
		if got := date(t, c.born).YearsTo(date(t, c.today)); got != c.want {
			t.Errorf("born %s, on %s: %d", c.born, c.today, got)
		}
	}
}
