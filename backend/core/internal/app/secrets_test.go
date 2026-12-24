package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/testvault"
	"binascore.local/backend/platform/vault"
)

func (s tester) secret(name string) object {
	s.t.Helper()
	for _, one := range s.items("/secrets") {
		if one := one.(object); one["name"] == name {
			return one
		}
	}
	s.t.Fatalf("no secret %s", name)
	return nil
}

// types puts a value into the Vault, as the form does.
func (s tester) types(name string, values object, expected string) string {
	s.t.Helper()
	id := newID()
	s.ask("POST", "/secrets/"+name+"/values/"+id, object{"values": values}, expected)
	return id
}

func (s tester) worksOnSecrets() {
	s.t.Helper()
	if err := s.app.secretWorker().Work(ctx, s.in()); err != nil {
		s.t.Fatal(err)
	}
}

func secretForm(version int, value string) object {
	return object{"version": version, "value": value, "keep_hours": 24, "every_days": 90, "reason": "planned"}
}

// A password goes into the Vault and nowhere else (A10.6), works after the
// second person only, and changes while everything runs.
func TestSecretsOfTheMessageProgram(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	type event struct{ signature, content string }
	got := make(chan event, 10)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- event{r.Header.Get("Binas-Signature"), string(b)}
	}))
	t.Cleanup(receiver.Close)
	id := newID()
	hook := "hook-" + id
	s.put("/hooks/"+id, object{"version": 0, "name": "Staff system", "address": receiver.URL, "events": []string{"organisation.office.saved"}, "active": true}, "")
	own := s.messageDatabase()
	s.until("the hook finds its place", func() bool {
		n := 0
		return own.QueryRow(ctx, `SELECT count(*) FROM hooks.place`).Scan(&n) == nil && n == 1
	})
	signedWith := func(what, key, office string) {
		t.Helper()
		s.office("District "+office, office, "District", s.top())
		select {
		case e := <-got:
			at, sum, _ := strings.Cut(strings.TrimPrefix(e.signature, "t="), ",v1=")
			h := hmac.New(sha256.New, []byte(key))
			fmt.Fprintf(h, "%s.%s", at, e.content)
			if hex.EncodeToString(h.Sum(nil)) != sum {
				t.Errorf("%s: signed with another key", what)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: no event", what)
		}
	}
	const first, second = "the first key of the hook", "the second key of the hook"

	if one := s.secret(hook); one["state"] != "missing" || fmt.Sprint(one["version"]) != "0" || one["text"] != "Signature for Staff system" {
		t.Errorf("nothing there yet: %v", one)
	}
	s.types(hook, object{"key": "short"}, "secret_short")
	s.types(hook, object{"key": " " + first}, "field_wrong")
	s.types(hook, object{"key": ""}, "field_missing")
	s.types(hook, object{"other": first}, "field_wrong")
	s.types("core-message", object{"key": first}, "made_here")
	s.types("unknown", object{"key": first}, "not_found")
	value := s.types(hook, object{"key": first}, "")
	s.ask("POST", "/secrets/"+hook+"/values/"+value, object{"values": object{"key": second}}, "value_there")

	// It waits for a second person, and nobody can use what another one typed.
	s.second.put("/secrets/"+hook, secretForm(0, value), "value_gone")
	s.put("/secrets/"+hook, secretForm(0, newID()), "value_gone")
	request := s.waits("PUT", "/secrets/"+hook, secretForm(0, value))
	if one := s.secret(hook); one["state"] != "missing" {
		t.Errorf("before the yes: %v", one)
	}
	s.second.says(request, "approve", "", 200, "approved")
	signedWith("first", first, "D1")
	if one := s.secret(hook); one["state"] != "good" || fmt.Sprint(one["version"]) != "1" || one["changed_by"] == nil || one["kept_until"] != nil {
		t.Errorf("after the yes: %v", one)
	}

	// A new one, and back to the one before.
	newer := s.types(hook, object{"key": second}, "")
	s.put("/secrets/"+hook, secretForm(0, newer), "changed_meanwhile")
	s.put("/secrets/"+hook, secretForm(1, newer), "")
	time.Sleep(4 * time.Second) // the message program asks for its settings every 3 seconds
	signedWith("second", second, "D2")
	s.worksOnSecrets()
	place := func(value string) string {
		return "secret/metadata/message-" + s.copy.config.Code + "/" + hook + "/" + value
	}
	testvault.Call(t, "GET", place(value), nil) // still kept
	if code, a := s.post("/secrets/"+hook+"/back", object{"version": 2}); code != 200 {
		t.Fatalf("back: %d %v", code, a)
	}
	time.Sleep(4 * time.Second)
	signedWith("back", first, "D3")
	if code, a := s.post("/secrets/"+hook+"/back", object{"version": 3}); code != 409 || a["code"] != "value_gone" {
		t.Errorf("back twice: %d %v", code, a)
	}
	s.worksOnSecrets()
	if _, there, err := s.in().Vault.SavedAt(ctx, strings.TrimPrefix(place(newer), "secret/metadata/")); there || err != nil {
		t.Errorf("the wrong one is still in the vault: %v", err)
	}
	testvault.Call(t, "GET", place(value), nil)

	// The core wrote the key and cannot read it, or write over it.
	var no *vault.Refused
	if _, err := s.in().Vault.Secret(ctx, strings.TrimPrefix(place(value), "secret/metadata/")); !errors.As(err, &no) || no.Status != 403 {
		t.Errorf("the core reads what is for the message program: %v", err)
	}
	if err := s.in().Vault.Put(ctx, strings.TrimPrefix(place(value), "secret/metadata/"), map[string]string{"key": "x"}); !errors.Is(err, vault.ErrThere) {
		t.Errorf("the core writes over a secret: %v", err)
	}
	for _, table := range []string{"platform.audit_line", "platform.event", "platform.request", "secrets.secret", "secrets.value", "approvals.request"} {
		if n := s.copy.db.Count(t, `SELECT count(*) FROM `+table+` x WHERE x::text LIKE '%key of the hook%'`); n != 0 {
			t.Errorf("%s holds the key", table)
		}
	}

	// A new key between the two programs. Nothing stops.
	door := "secret/data/inside-" + s.copy.config.Code + "/core-message"
	inVault := func() object { return testvault.Call(t, "GET", door, nil)["data"].(object)["data"].(object) }
	form := object{"version": 0, "keep_hours": 0, "every_days": 90, "reason": "known"}
	s.put("/secrets/core-message", with(form, object{"value": value}), "made_here")
	s.put("/secrets/core-message", form, "")
	s.put("/secrets/core-message", with(form, object{"version": 1}), "already_waits")
	s.worksOnSecrets()
	now := inVault()
	if now["key"] == testvault.InsideKey || now["previous"] != testvault.InsideKey {
		t.Errorf("no new key between the programs")
	}
	signedWith("with a new door", first, "D4")
	s.copy.db.Exec(t, `UPDATE secrets.secret SET previous_until = now() - interval '1 second' WHERE name = 'core-message'`)
	s.worksOnSecrets()
	if later := inVault(); later["key"] != now["key"] || later["previous"] != nil {
		t.Error("the key before stays")
	}
	if one := s.secret("core-message"); one["kept_until"] != nil || one["state"] != "good" {
		t.Errorf("door: %v", one)
	}

	// The message program closes new texts with a new key.
	keysOf := func() (n int) {
		if err := own.QueryRow(ctx, `SELECT count(*) FROM platform.data_key WHERE purpose = 'seal'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := keysOf()
	if code, a := s.post("/vault-keys/message-data/rotate", nil); code != 200 || keysOf() != before {
		t.Errorf("rotate: %d %v", code, a)
	}
	s.worksOnSecrets()
	if keysOf() != before+1 {
		t.Error("the message program has no new data key")
	}

	// Who may do what: every line of the policies has a sentence.
	v := s.read("/vault")
	if v["state"] != "open" || v["money_stopped"] != false || len(v["programs"].([]any)) != 2 {
		t.Errorf("vault: %v", v)
	}
	for _, p := range v["programs"].([]any) {
		for _, may := range p.(object)["may"].([]any) {
			if strings.Contains(may.(string), "/") {
				t.Errorf("without a sentence: %s", may)
			}
		}
	}
}

func (s tester) messageDatabase() *pgx.Conn {
	s.t.Helper()
	u, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	u.Path = "/message_" + s.copy.db.Name
	own, err := pgx.Connect(ctx, u.String())
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { own.Close(ctx) })
	return own
}

func TestEncryptionKeysAndDates(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	keys := func(name string) object {
		for _, k := range s.items("/vault-keys") {
			if k := k.(object); k["name"] == name {
				return k
			}
		}
		t.Fatalf("no key %s", name)
		return nil
	}

	// Old data opens after the change of the key (A10.7).
	request := s.waits("POST", "/vault-keys/core-data/rotate", nil)
	if k := keys("core-data"); fmt.Sprint(k["version"]) != "1" || k["busy"] != false {
		t.Errorf("before the yes: %v", k)
	}
	s.second.says(request, "approve", "", 200, "approved")
	if k := keys("core-data"); k["busy"] != true {
		t.Errorf("approved: %v", k)
	}
	if code, a := s.post("/vault-keys/core-data/rotate", nil); code != 409 || a["code"] != "already_waits" {
		t.Errorf("twice: %d %v", code, a)
	}
	s.worksOnSecrets()
	if k := keys("core-data"); fmt.Sprint(k["version"]) != "2" || k["busy"] != false {
		t.Errorf("done: %v", k)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.data_key WHERE purpose = 'seal'`); n != 2 {
		t.Errorf("%d data keys", n)
	}
	mine, err := s.in().Keys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := mine.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	id, _ := s.newUser("later.user", nil)
	var versions []int
	rows, err := s.copy.db.Owner.Query(ctx, `SELECT DISTINCT get_byte(phone, 3) FROM access.user_account ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	if versions, err = pgx.CollectRows(rows, pgx.RowTo[int]); err != nil || !slices.Equal(versions, []int{1, 2}) {
		t.Errorf("closed with the keys %v, %v", versions, err)
	}
	for _, user := range []string{s.user.String(), id} {
		if phone := fmt.Sprint(s.read("/users/" + user)["phone"]); len(phone) < 6 {
			t.Errorf("the phone does not open: %q", phone)
		}
	}
	if code, _ := s.post("/vault-keys/core-audit/rotate", nil); code != 200 {
		t.Error("the key of the audit trail")
	}
	s.worksOnSecrets()
	if k := keys("core-audit"); fmt.Sprint(k["version"]) != "2" {
		t.Errorf("audit: %v", k)
	}

	// The access to the files, first put there by the script of the server.
	place := "secret/data/core-" + s.copy.config.Code + "/files"
	testvault.Call(t, "POST", place, object{"data": object{"access_key": "test", "secret_key": "wrong"}})
	bucket := "t" + s.copy.vault.Institution
	makeBucket(t, bucket)
	s.put("/connections/files", object{"version": 0, "sender": "s3", "address": os.Getenv("TEST_STORAGE"), "bucket": bucket, "encryption": "none"}, "")
	works := func() any {
		_, a := s.post("/connections/files/test", object{"title": "", "text": ""})
		return a["ok"]
	}
	if one := s.secret("files"); one["state"] != "good" || fmt.Sprint(one["version"]) != "0" || works() != false {
		t.Errorf("from the script: %v", one)
	}
	value := s.types("files", object{"access_key": "test", "secret_key": "testtest"}, "")
	s.put("/secrets/files", with(secretForm(0, value), object{"keep_hours": 0}), "")
	if works() != true {
		t.Error("the new access does not work")
	}
	s.copy.db.Exec(t, `UPDATE secrets.secret SET previous_until = now() - interval '1 second' WHERE name = 'files'`)
	s.worksOnSecrets()
	if _, there, err := s.in().Vault.SavedAt(ctx, "core-"+s.copy.config.Code+"/files"); there || err != nil {
		t.Errorf("the one from the script is still there: %v", err)
	}
	if works() != true {
		t.Error("the new access went with the old one")
	}
	// What nobody approved leaves the Vault after a month.
	left := s.types("files", object{"access_key": "a", "secret_key": "b"}, "")
	s.worksOnSecrets()
	at := "core-" + s.copy.config.Code + "/files/" + left
	if _, there, _ := s.in().Vault.SavedAt(ctx, at); !there {
		t.Error("a value that waits is gone")
	}
	s.copy.db.Exec(t, `UPDATE secrets.value SET put_at = now() - interval '31 days' WHERE place = $1`, at)
	s.worksOnSecrets()
	if _, there, _ := s.in().Vault.SavedAt(ctx, at); there {
		t.Error("a value that nobody approved stays")
	}
	s.put("/secrets/files", secretForm(1, left), "value_gone")

	// The day comes: once a message to the administrators, and the keys
	// between the programs change without anybody.
	look := func() {
		t.Helper()
		if err := s.app.secretWorker().LookAtDates(ctx, s.in()); err != nil {
			t.Fatal(err)
		}
	}
	look()
	if n := strings.Count(s.notices(), "Change a password or key"); n != 0 {
		t.Errorf("%d reminders too early", n)
	}
	s.put("/secrets/core-report", object{"version": 0, "keep_hours": 0, "every_days": 90, "reason": "planned"}, "")
	s.worksOnSecrets()
	s.copy.db.Exec(t, `UPDATE secrets.secret SET changed_at = now() - interval '80 days'`)
	if one := s.secret("files"); one["state"] != "soon" {
		t.Errorf("soon: %v", one)
	}
	s.copy.db.Exec(t, `UPDATE secrets.secret SET changed_at = now() - interval '91 days'`)
	if one := s.secret("files"); one["state"] != "due" {
		t.Errorf("due: %v", one)
	}
	look()
	look()
	if n := strings.Count(s.notices(), "Change a password or key"); n != 1 {
		t.Errorf("%d reminders", n)
	}
	if one := s.secret("core-report"); fmt.Sprint(one["version"]) != "2" || one["changed_by"] != nil {
		t.Errorf("the key between the programs: %v", one)
	}
	testvault.Call(t, "POST", "secret/data/system/vault-backup", object{"data": object{"at": "2026-12-24T02:30:00Z"}})
	if v := s.read("/vault"); v["backup_at"] != "2026-12-24T02:30:00Z" {
		t.Errorf("backup: %v", v)
	}

	// Who only sees the page changes nothing.
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Looks", "offices": "all"}), "")
	s.cells("", [3]string{"Looks", "secrets.secret.save", "see"})
	_, code := s.newUser("looks.only", object{"roles": []any{s.as("Looks")}})
	looks := s.begin("looks.only", code)
	looks.items("/secrets")
	looks.ask("POST", "/secrets/files/values/"+newID(), object{"values": object{"access_key": "a", "secret_key": "b"}}, "not_allowed")
}
