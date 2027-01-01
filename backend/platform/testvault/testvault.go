// Package testvault gives a test its own keys, policies and logins in a real
// Vault. The policies are the files that are used on the servers.
package testvault

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/platform/vault"
)

// Vault holds what one institution has in the Vault.
type Vault struct {
	program     string
	Institution string
	DataKey     string
	AuditKey    string
	// Config signs in as the running program.
	Config vault.Config
}

// New sets up one institution of the core the way deploy/vault does it. The
// database name may be empty when the test needs no database login.
func New(t testing.TB, database string) Vault {
	t.Helper()
	return For(t, "core", "t"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], database)
}

// For does it for any program. Programs of the same institution share the key
// of the door between them.
func For(t testing.TB, program, institution, database string) Vault {
	t.Helper()
	if os.Getenv("TEST_VAULT_ADDRESS") == "" {
		t.Fatal("TEST_VAULT_ADDRESS is not set; run the tests with: make test")
	}
	v := Vault{program: program, Institution: institution}
	v.DataKey, v.AuditKey = v.name("data"), v.name("audit")
	for path, body := range map[string]any{
		"sys/mounts/transit":  map[string]string{"type": "transit"},
		"sys/mounts/database": map[string]string{"type": "database"},
		"sys/auth/approle":    map[string]string{"type": "approle"},
	} {
		_, _ = call("POST", path, body) // another test may have done it already
	}
	Call(t, "POST", "transit/keys/"+v.DataKey, map[string]string{"type": "aes256-gcm96"})
	Call(t, "POST", "transit/keys/"+v.AuditKey, map[string]string{"type": "ed25519"})
	for _, door := range []string{"core-message", "core-report", "core-partner", "core-client"} {
		Call(t, "POST", "secret/data/inside-"+institution+"/"+door, map[string]any{"data": map[string]string{"key": InsideKey}})
	}
	if database != "" {
		Call(t, "POST", "database/config/"+database, map[string]any{
			"plugin_name": "postgresql-database-plugin", "allowed_roles": "*",
			"connection_url": "postgresql://{{username}}:{{password}}@127.0.0.1:5432/" + database + "?sslmode=disable",
			"username":       "postgres", "password": "test"})
		v.Role(t, database, "1h")
	}
	v.Config = v.Program(t, "app")
	return v
}

// InsideKey opens the door between the programs in every test.
const InsideKey = "the key between two programs in a test"

func (v Vault) name(what string) string { return v.program + "-" + v.Institution + "-" + what }

// Role says how the database logins of the program are made.
func (v Vault) Role(t testing.TB, database, ttl string) {
	t.Helper()
	group := "binas_app"
	if v.program == "report" {
		group = "binas_report"
	}
	Call(t, "POST", "database/roles/"+v.name("app"), map[string]any{
		"db_name": database, "default_ttl": ttl, "max_ttl": ttl,
		"creation_statements": []string{`CREATE ROLE "{{name}}" LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE ` + group}})
}

// Program makes the access of "app" or "owner".
func (v Vault) Program(t testing.TB, who string) vault.Config {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	policy, err := os.ReadFile(filepath.Join(filepath.Dir(here), "../../../deploy/vault/policies/"+v.program+"-"+who+".hcl"))
	if err != nil {
		t.Fatal(err)
	}
	name := v.name(who)
	Call(t, "PUT", "sys/policies/acl/"+name, map[string]string{
		"policy": strings.ReplaceAll(string(policy), "INSTITUTION", v.Institution)})
	Call(t, "POST", "auth/approle/role/"+name, map[string]any{"token_policies": name, "token_ttl": "1h"})
	folder := t.TempDir()
	write := func(file, path, field, method string) string {
		data := Call(t, method, path, map[string]string{})["data"].(map[string]any)
		file = filepath.Join(folder, file)
		if err := os.WriteFile(file, []byte(data[field].(string)), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	return vault.Config{Address: os.Getenv("TEST_VAULT_ADDRESS"), Grace: 15 * time.Minute,
		RoleFile:   write("role", "auth/approle/role/"+name+"/role-id", "role_id", "GET"),
		SecretFile: write("secret", "auth/approle/role/"+name+"/secret-id", "secret_id", "POST")}
}

// Open signs in as the running program.
func (v Vault) Open(t testing.TB) *vault.Client {
	t.Helper()
	c, err := vault.Open(context.Background(), v.Config, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Call sends a request as the administrator of the test Vault.
func Call(t testing.TB, method, path string, body any) map[string]any {
	t.Helper()
	a, err := call(method, path, body)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func call(method, path string, body any) (map[string]any, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequest(method, os.Getenv("TEST_VAULT_ADDRESS")+"/v1/"+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Vault-Token", os.Getenv("TEST_VAULT_TOKEN"))
	w, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer w.Body.Close()
	text, _ := io.ReadAll(w.Body)
	if w.StatusCode >= 300 {
		return nil, fmt.Errorf("test vault: %s %s: %d %s", method, path, w.StatusCode, text)
	}
	answer := map[string]any{}
	if len(text) > 0 {
		err = json.Unmarshal(text, &answer)
	}
	return answer, err
}
