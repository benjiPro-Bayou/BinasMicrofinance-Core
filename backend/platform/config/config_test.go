package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const one = `{"code":"a","hosts":["a.test"],"database":{"host":"db","name":"a","vault_role":"r","tls":"verify-full"},"audit_storage":{"endpoint":"s:9000","bucket":"b","secret":"s","keep_days":3653},"file_storage":{"endpoint":"s:9000","bucket":"files","secret":"f"}}`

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
	}, "core")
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
		"live without copy":  {"live", "[" + one[:strings.Index(one, `,"audit_storage"`)] + one[strings.Index(one, `,"file_storage"`):] + "]"},
		"live without files": {"live", "[" + one[:strings.Index(one, `,"file_storage"`)] + "}]"},
		"files not hidden":   {"live", "[" + strings.Replace(one, `"secret":"f"`, `"secret":"f","plain":true`, 1) + "]"},
		"one bucket for all": {"test", "[" + strings.Replace(one, `"files"`, `"b"`, 1) + "]"},
		"copy not elsewhere": {"live", "[" + strings.Replace(one, `"secret":"f"`, `"secret":"f","copy":"s:9000"`, 1) + "]"},
		"two audit copies":   {"live", "[" + strings.Replace(one, `"secret":"s"`, `"secret":"s","copy":"t:9000"`, 1) + "]"},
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

func TestSeveralServersAndCopies(t *testing.T) {
	d := Database{Host: "db-1, db-2", Name: "a", TLSRootFile: "/a.pem"}
	for _, c := range []struct {
		d    Database
		want string
	}{
		{Database{Host: "db", Name: "a", TLS: "disable"}, "postgres://db:5432/a?sslmode=disable"},
		{d, "postgres://db-1:5432,db-2:5432/a?sslmode=verify-full&sslrootcert=%2Fa.pem&target_session_attrs=read-write"},
		{Database{Host: d.Host, Name: "a", Copy: true}, "postgres://db-1:5432,db-2:5432/a?sslmode=verify-full&target_session_attrs=prefer-standby"},
		{Database{Host: d.Host, Name: "a", Copy: true}.InCharge(), "postgres://db-1:5432,db-2:5432/a?sslmode=verify-full&target_session_attrs=read-write"},
	} {
		if got := c.d.URL(); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
	// The core reads what it has just written, so it never works with a copy.
	if err := load(t, "test", "["+strings.Replace(one, `"name":"a"`, `"name":"a","copy":true`, 1)+"]"); err == nil {
		t.Error("the core was given a copy")
	}
	file := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(file, []byte("["+one+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadWith("live", file, "https://vault-1:8200 https://vault-2:8200"); err != nil {
		t.Errorf("several servers of the Vault: %v", err)
	}
	if err := loadWith("live", file, "https://vault-1:8200 http://vault-2:8200"); err == nil {
		t.Error("one server of the Vault without encryption was accepted")
	}
}

func TestTheTestSender(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(file, []byte("["+one+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func(environment, sender, message string) (Config, error) {
		return Load(func(name string) string {
			return map[string]string{"BINAS_ENVIRONMENT": environment, "BINAS_INSTITUTIONS": file, "BINAS_VAULT_ADDRESS": "https://vault:8200",
				"BINAS_VAULT_ROLE_FILE": "r", "BINAS_VAULT_SECRET_FILE": "s", "BINAS_TEST_SENDER": sender, "BINAS_MESSAGE_ADDRESS": message}[name]
		}, "message")
	}
	for _, environment := range []string{"dev", "test", "training", "live"} {
		if c, err := load(environment, "", ""); err != nil || c.TestSender {
			t.Errorf("%s: it must be off by itself: %v", environment, err)
		}
	}
	if c, err := load("test", "on", ""); err != nil || !c.TestSender {
		t.Errorf("test: %v", err)
	}
	if _, err := load("live", "on", ""); err == nil {
		t.Error("live started with the test sender")
	}
	byHand := func(environment string) (Config, error) {
		return Load(func(name string) string {
			return map[string]string{"BINAS_ENVIRONMENT": environment, "BINAS_INSTITUTIONS": file, "BINAS_VAULT_ADDRESS": "https://vault:8200",
				"BINAS_VAULT_ROLE_FILE": "r", "BINAS_VAULT_SECRET_FILE": "s", "BINAS_NIGHTS_BY_HAND": "on"}[name]
		}, "message")
	}
	if c, err := byHand("test"); err != nil || !c.NightsByHand {
		t.Errorf("test with nights by hand: %v", err)
	}
	if _, err := byHand("live"); err == nil {
		t.Error("live started without its nights")
	}
	if _, err := load("live", "", "http://message:8081"); err == nil {
		t.Error("live without encryption between the programs was accepted")
	}
}
