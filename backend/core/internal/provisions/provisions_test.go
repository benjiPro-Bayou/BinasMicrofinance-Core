package provisions

import (
	"testing"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
)

func TestEndsOfMonths(t *testing.T) {
	for text, want := range map[string][2]bool{ // Gregorian, Ethiopian
		"2026-01-31": {true, false},
		"2026-01-08": {false, true}, // Tahsas 30
		"2026-07-07": {false, true}, // Sene 30, the end of the year
		"2026-09-05": {false, false},
		"2026-09-10": {false, true}, // Pagume 5
		"2027-09-10": {false, false},
		"2027-09-11": {false, true}, // Pagume 6
		"2026-10-10": {false, true}, // Meskerem 30
		"2027-10-11": {false, true}, // one day later after a long year
		"2024-02-29": {true, false},
		"2000-09-10": {false, true},
	} {
		d, err := day.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]bool{monthEnds(coreapi.ProvisionGregorian, d), monthEnds(coreapi.ProvisionEthiopian, d)}; got != want {
			t.Errorf("%s: %v, not %v", text, got, want)
		}
	}
}
