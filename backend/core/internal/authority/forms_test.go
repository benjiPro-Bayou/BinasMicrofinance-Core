package authority

import (
	"testing"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
)

func TestPeriods(t *testing.T) {
	t.Parallel()
	d := func(text string) day.Date {
		at, err := day.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	for _, x := range []struct {
		every            coreapi.AuthorityFormInputEvery
		day, from, until string
	}{
		{coreapi.OfWeek, "2026-12-27", "2026-12-21", "2026-12-27"},
		{coreapi.OfWeek, "2026-12-28", "2026-12-28", "2027-01-03"},
		{coreapi.OfMonth, "2027-02-28", "2027-02-01", "2027-02-28"},
		{coreapi.OfQuarter, "2026-07-08", "2026-07-08", "2026-10-07"},
		{coreapi.OfQuarter, "2027-01-07", "2026-10-08", "2027-01-07"},
		{coreapi.OfQuarter, "2027-07-07", "2027-04-08", "2027-07-07"},
		{coreapi.OfYear, "2027-07-07", "2026-07-08", "2027-07-07"},
	} {
		if from, until := periodOf(x.every, d(x.day), d("2026-07-08")); from != d(x.from) || until != d(x.until) {
			t.Errorf("%s of %s: %s to %s", x.every, x.day, from, until)
		}
	}
}
