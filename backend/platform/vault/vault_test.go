package vault_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
	"binascore.local/backend/platform/vault"
)

var (
	ctx   = context.Background()
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
)

func TestKeysAndSignatures(t *testing.T) {
	v := testvault.New(t, "")
	c := v.Open(t)
	open, closed, err := c.NewKey(ctx, v.DataKey)
	if err != nil || len(open) != 32 {
		t.Fatalf("NewKey: %d bytes, %v", len(open), err)
	}
	// The key of the Vault is changed; the closed data key still opens.
	testvault.Call(t, "POST", "transit/keys/"+v.DataKey+"/rotate", nil)
	again, err := c.OpenKey(ctx, v.DataKey, closed)
	if err != nil || string(again) != string(open) {
		t.Errorf("OpenKey after rotation: %v", err)
	}

	first, err := c.Sign(ctx, v.AuditKey, []byte("batch"))
	if err != nil {
		t.Fatal(err)
	}
	testvault.Call(t, "POST", "transit/keys/"+v.AuditKey+"/rotate", nil)
	second, err := c.Sign(ctx, v.AuditKey, []byte("batch"))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := c.PublicKeys(ctx, v.AuditKey)
	if err != nil {
		t.Fatal(err)
	}
	if !keys.Verify([]byte("batch"), first) || !keys.Verify([]byte("batch"), second) {
		t.Error("a good signature was refused")
	}
	if keys.Verify([]byte("other"), first) || keys.Verify([]byte("batch"), "vault:v9:AAAA") || keys.Verify([]byte("batch"), "") {
		t.Error("a wrong signature was accepted")
	}
}

func TestAProgramSeesOnlyItsOwnInstitution(t *testing.T) {
	one, two := testvault.New(t, ""), testvault.New(t, "")
	c := one.Open(t)
	var refused *vault.Refused
	if _, _, err := c.NewKey(ctx, two.DataKey); !errors.As(err, &refused) {
		t.Errorf("the key of another institution: %v", err)
	}
	if _, err := c.Sign(ctx, two.AuditKey, []byte("x")); !errors.As(err, &refused) {
		t.Errorf("the signature of another institution: %v", err)
	}
	owner, err := vault.Open(ctx, one.Program(t, "owner"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Sign(ctx, one.AuditKey, []byte("x")); !errors.As(err, &refused) {
		t.Errorf("the owner of the tables can sign the audit trail: %v", err)
	}
}

// Criterion A10.6: a secret changes without stopping the system.
func TestTheDatabasePasswordChangesWhileTheProgramWorks(t *testing.T) {
	db := testdb.New(t)
	v := testvault.New(t, db.Name)
	v.Role(t, db.Name, "4s")
	logins := v.Open(t).DatabaseLogins("core-" + v.Institution + "-app")
	address, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	address.User, address.Path = nil, "/"+db.Name
	pool, err := database.Open(ctx, address.String(), func(ctx context.Context) (string, string, error) {
		l, err := logins.Current(ctx)
		return l.User, l.Password, err
	}, database.Options{MaxConnections: 4, StatementTimeout: time.Second, LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	users := map[string]bool{}
	for end := time.Now().Add(9 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		pool.Reset() // new connections, as after ten minutes
		var user string
		if err := pool.QueryRow(ctx, `SELECT session_user FROM platform.split_table LIMIT 1`).Scan(&user); err != nil {
			t.Fatalf("after %d users: %v", len(users), err)
		}
		users[user] = true
	}
	if len(users) < 3 {
		t.Errorf("only %d different database users in 9 seconds", len(users))
	}
}

// Rule R33: loaded keys work for a set time, then money stops until the Vault
// is back.
func TestMoneyStopsWithoutTheVault(t *testing.T) {
	v := testvault.New(t, "")
	target, _ := url.Parse(v.Config.Address)
	var away atomic.Bool
	forward := httputil.NewSingleHostReverseProxy(target)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away.Load() {
			w.WriteHeader(503) // the answer of a sealed Vault
			return
		}
		forward.ServeHTTP(w, r)
	}))
	defer server.Close()
	v.Config.Address, v.Config.Grace = server.URL, 300*time.Millisecond
	c := v.Open(t)
	if err := c.MoneyAllowed(); err != nil {
		t.Fatal(err)
	}
	away.Store(true)
	if _, _, err := c.NewKey(ctx, v.DataKey); !errors.Is(err, vault.ErrUnreachable) {
		t.Errorf("a sealed Vault: %v", err)
	}
	if err := c.MoneyAllowed(); err != nil {
		t.Errorf("money stopped before the set time: %v", err)
	}
	time.Sleep(400 * time.Millisecond)
	if err := c.MoneyAllowed(); !errors.Is(err, vault.ErrMoneyStopped) {
		t.Errorf("money still moves: %v", err)
	}
	away.Store(false)
	if _, _, err := c.NewKey(ctx, v.DataKey); err != nil {
		t.Fatal(err)
	}
	if err := c.MoneyAllowed(); err != nil {
		t.Errorf("the Vault is back: %v", err)
	}
}

// The Vault takes the database logins of a session away when it ends. So a new
// session takes a new login, although the old one would have more time.
func TestAnEndedSessionStartsAgain(t *testing.T) {
	db := testdb.New(t)
	v := testvault.New(t, db.Name)
	testvault.Call(t, "POST", "auth/approle/role/core-"+v.Institution+"-app", map[string]any{"token_ttl": "1s", "token_max_ttl": "1s"})
	c := v.Open(t)
	logins := c.DatabaseLogins("core-" + v.Institution + "-app")
	first, err := logins.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := logins.Current(ctx); err != nil || again != first {
		t.Errorf("a login is used more than once: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, _, err := c.NewKey(ctx, v.DataKey); err != nil {
		t.Errorf("after the Vault ended the session: %v", err)
	}
	if fresh, err := logins.Current(ctx); err != nil || fresh == first {
		t.Errorf("the login of the ended session is still used: %v", err)
	}
}

// Three servers of one Vault: work goes on when one is gone or closed.
func TestAnotherServerAnswers(t *testing.T) {
	v := testvault.New(t, "")
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer closed.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	real := v.Config.Address
	v.Config.Address = gone.URL + " " + closed.URL + " " + real
	c := v.Open(t)
	if _, _, err := c.NewKey(ctx, v.DataKey); err != nil {
		t.Errorf("with one of three: %v", err)
	}
	v.Config.Address = gone.URL + " " + closed.URL
	if _, err := vault.Open(ctx, v.Config, quiet); !errors.Is(err, vault.ErrUnreachable) {
		t.Errorf("with none: %v", err)
	}
}
