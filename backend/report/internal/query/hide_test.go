package query

import "testing"

func TestHide(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{"": "", "1234": "1234", "12345": "•2345", "0001-01-000123-4": "••••-••-•••123-4", "Hana 0911 22 33 44": "Hana •••• •• 33 44"} {
		if got := hide(text); got != want {
			t.Errorf("%q shows %q, want %q", text, got, want)
		}
	}
}
