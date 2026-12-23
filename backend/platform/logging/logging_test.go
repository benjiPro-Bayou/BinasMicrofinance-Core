package logging

import (
	"strings"
	"testing"
)

func TestSecretsAreHidden(t *testing.T) {
	var out strings.Builder
	New(&out, "core", "1").Info("sign in", "user", "abebe", "password", "alpha", "client_phone", "beta", "PIN", "gamma", "shipping", "kept")
	for _, secret := range []string{"alpha", "beta", "gamma"} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("%q is in the log: %s", secret, &out)
		}
	}
	if !strings.Contains(out.String(), "kept") || !strings.Contains(out.String(), "abebe") {
		t.Errorf("too much is hidden: %s", &out)
	}
}
