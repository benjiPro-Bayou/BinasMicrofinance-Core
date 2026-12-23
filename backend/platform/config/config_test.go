package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const one = `{"code":"a","hosts":["a.test"],"database":{"host":"db","name":"a","user":"u","password_file":"p","tls":"verify-full"}}`

func load(t *testing.T, environment, institutions string) error {
	file := filepath.Join(t.TempDir(), "institutions.json")
	if err := os.WriteFile(file, []byte(institutions), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(func(name string) string {
		return map[string]string{"BINAS_ENVIRONMENT": environment, "BINAS_INSTITUTIONS": file}[name]
	})
	return err
}

func TestUnsafeSettingsAreRefused(t *testing.T) {
	if err := load(t, "live", "["+one+"]"); err != nil {
		t.Errorf("good settings: %v", err)
	}
	two := func(old, new string) string { return "[" + one + "," + strings.Replace(one, old, new, 1) + "]" }
	bad := map[string][2]string{
		"no environment":     {"", "[" + one + "]"},
		"other environment":  {"production", "[" + one + "]"},
		"no institution":     {"test", "[]"},
		"unknown field":      {"test", `[{"password":"x"}]`},
		"same code twice":    {"test", "[" + one + "," + one + "]"},
		"live not encrypted": {"live", "[" + strings.Replace(one, "verify-full", "disable", 1) + "]"},
		"same host": {"test", strings.Replace(two(`"code":"a"`, `"code":"b"`), `"name":"a","user":"u","password_file":"p","tls":"verify-full"}}]`,
			`"name":"b","user":"u","password_file":"p"}}]`, 1)},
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
}
