package delivery

import (
	"testing"
	"time"

	"binascore.local/backend/platform/inside"
)

func TestQuietHours(t *testing.T) {
	night := inside.MessageSettings{TimeZone: "Africa/Addis_Ababa", QuietFrom: "21:00", QuietUntil: "07:00"}
	noon := inside.MessageSettings{TimeZone: "Africa/Addis_Ababa", QuietFrom: "12:00", QuietUntil: "14:00"}
	for _, c := range []struct {
		settings  inside.MessageSettings
		class     inside.Class
		at, start string // UTC; Addis Ababa is three hours ahead
	}{
		{night, inside.ReminderClass, "2026-12-31T19:30:00Z", "2027-01-01T04:00:00Z"},
		{night, inside.BulkClass, "2026-12-31T23:00:00Z", "2027-01-01T04:00:00Z"},
		{night, inside.ReminderClass, "2026-12-31T18:00:00Z", "2027-01-01T04:00:00Z"},
		{night, inside.ReminderClass, "2026-12-31T17:59:00Z", "2026-12-31T17:59:00Z"},
		{night, inside.ReminderClass, "2026-12-31T04:00:00Z", "2026-12-31T04:00:00Z"},
		{night, inside.SecurityClass, "2026-12-31T23:00:00Z", "2026-12-31T23:00:00Z"},
		{night, inside.PaymentClass, "2026-12-31T23:00:00Z", "2026-12-31T23:00:00Z"},
		{noon, inside.ReminderClass, "2026-12-31T10:00:00Z", "2026-12-31T11:00:00Z"},
	} {
		at, _ := time.Parse(time.RFC3339, c.at)
		if got := notBefore(&c.settings, c.class, at).UTC().Format(time.RFC3339); got != c.start {
			t.Errorf("%s %s: %s, want %s", c.class, c.at, got, c.start)
		}
	}
}
