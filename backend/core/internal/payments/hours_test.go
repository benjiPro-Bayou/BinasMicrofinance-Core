package payments

import "testing"

func TestHoursOfAPartner(t *testing.T) {
	for _, c := range []struct {
		clock, from, until string
		open               bool
	}{
		{"00:00", "00:00", "23:59", true}, {"23:58", "00:00", "23:59", true}, {"23:59", "00:00", "23:59", true},
		{"07:59", "08:00", "17:00", false}, {"08:00", "08:00", "17:00", true}, {"16:59", "08:00", "17:00", true}, {"17:00", "08:00", "17:00", false}, {"23:59", "08:00", "17:00", false},
	} {
		if got := inHours(c.clock, c.from, c.until); got != c.open {
			t.Errorf("%s in %s to %s: %v", c.clock, c.from, c.until, got)
		}
	}
}
