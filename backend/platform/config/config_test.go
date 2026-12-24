package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const one = `{"code":"a","hosts":["a.test"],"database":{"host":"db","name":"a","vault_role":"r","tls":"verify-full"},"audit_storage":{"endpoint":"s:9000","bucket":"b","secret":"s","keep_days":3653}}`

func load(t *testing.T, environment, institutions string) error {
	file := filepath.Join(t.TempDir(), "institutions.json")
	if err := os.WriteFile(file, []byte(institutions), 0o600); err != nil {
		t.Fatal(err)
	}
	return loadWith(environment, file, "https://vault:8200")
}

func loadWith(environment, file, address string) error {
	_, err := Load(func(name string) string {
		return map[string]string{"BINAS_ENVIRONMENT": environment, "BINAS_INSTITUTIONS": file,
			"BINAS_VAULT_ADDRESS": address, "BINAS_VAULT_ROLE_FILE": "r", "BINAS_VAULT_SECRET_FILE": "s"}[name]
	})
	return err
}

func TestUnsafeSettingsAreRefused(t *testing.T) {
	if err := load(t, "live", "["+one+"]"); err != nil {
		t.Errorf("good settings: %v", err)
	}
	bad := map[string][2]string{
		"no environment":     {"", "[" + one + "]"},
		"other environment":  {"production", "[" + one + "]"},
		"no institution":     {"test", "[]"},
		"unknown field":      {"test", `[{"password":"x"}]`},
		"same code twice":    {"test", "[" + one + "," + one + "]"},
		"live not encrypted": {"live", "[" + strings.Replace(one, "verify-full", "disable", 1) + "]"},
		"same host":          {"test", "[" + one + "," + strings.Replace(strings.Replace(one, `"code":"a"`, `"code":"b"`, 1), `"name":"a"`, `"name":"b"`, 1) + "]"},
		"storage not locked": {"live", "[" + strings.Replace(one, "3653", "30", 1) + "]"},
		"live without copy":  {"live", "[" + one[:strings.Index(one, `,"audit_storage"`)] + "}]"},
	}
	for name, c := range bad {
		if err := load(t, c[0], c[1]); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	shared := strings.Replace(strings.Replace(one, `"code":"a"`, `"code":"b"`, 1), "a.test", "b.test", 1)
	if err := load(t, "test", "["+one+","+shared+"]"); err == nil || !strings.Contains(err.Error(), "own database") {
		t.Errorf("two institutions in one database: %v", err)
	}
	file := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(file, []byte("["+one+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadWith("live", file, "http://vault:8200"); err == nil {
		t.Error("live without encryption to the Vault was accepted")
	}
}
