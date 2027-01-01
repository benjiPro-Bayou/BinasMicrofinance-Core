package personal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
)

var ctx = context.Background()

func addKey(t *testing.T, db testdb.Database, v personal.Vault, key string) {
	t.Helper()
	if err := pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
		_, err := personal.AddKey(ctx, tx, v, key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Criterion A10.7: a copy of the database shows no phone number, and old
// values open after the key was changed.
func TestSealedValues(t *testing.T) {
	db := testdb.New(t)
	v := testvault.New(t, "")
	client := v.Open(t)
	addKey(t, db, client, v.DataKey)
	keys, err := personal.Load(ctx, db.App, client, v.DataKey)
	if err != nil {
		t.Fatal(err)
	}
	other, err := personal.Load(ctx, db.App, client, v.DataKey) // a second server
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(t, `CREATE TABLE public.person (id text, phone bytea, phone_search bytea); GRANT ALL ON public.person TO binas_app`)
	const place, phone = "clients.person.phone", "+251911234567"
	save := func(id string) {
		sealed, err := keys.Seal(place, id, personal.New(phone))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.App.Exec(ctx, `INSERT INTO public.person VALUES ($1, $2, $3)`, id, sealed, keys.SearchValue(place, phone)); err != nil {
			t.Fatal(err)
		}
	}
	save("one")
	addKey(t, db, client, v.DataKey)
	testvault.Call(t, "POST", "transit/keys/"+v.DataKey+"/rotate", nil)
	if err := keys.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	save("two")

	sealed := map[string][]byte{}
	for _, id := range []string{"one", "two"} {
		var b []byte
		// "other" has not heard of the new key yet and must find it by itself.
		if err := db.App.QueryRow(ctx, `SELECT phone FROM public.person WHERE id = $1`, id).Scan(&b); err != nil {
			t.Fatal(err)
		}
		got, err := other.Open(ctx, place, id, b)
		if err != nil || got.Reveal() != phone {
			t.Errorf("%s: %q, %v", id, got.Reveal(), err)
		}
		sealed[id] = b
	}
	if sealed["one"][3] != 1 || sealed["two"][3] != 2 {
		t.Errorf("versions %d and %d", sealed["one"][3], sealed["two"][3])
	}
	var found int
	if err := db.App.QueryRow(ctx, `SELECT count(*) FROM public.person WHERE phone_search = $1`,
		other.SearchValue(place, phone)).Scan(&found); err != nil || found != 2 {
		t.Errorf("search found %d, %v", found, err)
	}

	// A value moved to another record or field, or changed, does not open.
	for name, try := range map[string]func() error{
		"other record": func() error { _, err := keys.Open(ctx, place, "two", sealed["one"]); return err },
		"other field":  func() error { _, err := keys.Open(ctx, "clients.person.name", "one", sealed["one"]); return err },
		"changed": func() error {
			b := bytes.Clone(sealed["one"])
			b[len(b)-1] ^= 1
			_, err := keys.Open(ctx, place, "one", b)
			return err
		},
		"unknown key": func() error {
			b := bytes.Clone(sealed["one"])
			b[2] = 9
			_, err := keys.Open(ctx, place, "one", b)
			return err
		},
		"too short": func() error { _, err := keys.Open(ctx, place, "one", []byte{1}); return err },
	} {
		if err := try(); !errors.Is(err, personal.ErrSeal) {
			t.Errorf("%s: %v", name, err)
		}
	}

	var all string
	if err := db.Owner.QueryRow(ctx, `SELECT string_agg(p::text || encode(phone, 'escape'), ' ') || (SELECT string_agg(k::text, ' ') FROM platform.data_key k)
		FROM public.person p`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(all, "911234567") {
		t.Error("the phone number is readable in the database")
	}
}

func TestAPlainValueDoesNotSlipOut(t *testing.T) {
	secret := personal.New("+251 911 234567")
	if _, err := json.Marshal(map[string]any{"phone": secret}); err == nil {
		t.Error("it can be written as JSON")
	}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "value", secret)
	for _, text := range []string{log.String(), fmt.Sprint(secret), fmt.Sprintf("%v %+v %#v %s %q", secret, secret, secret, secret, secret)} {
		if strings.Contains(text, "251 911") { // 911 alone may be in the time of the log line
			t.Errorf("it is readable: %s", text)
		}
	}
	if got := secret.String(); got != "+••• ••• ••4567" {
		t.Errorf("hidden form: %s", got)
	}
	for value, want := range map[string]string{"": "", "1234": "••••", "1234567": "•••••••", "0001010008124": "•••••••••8124", "ሀለሐመሠረሰሸ": "••••ሠረሰሸ"} {
		if got := personal.Hide(value, 4); got != want {
			t.Errorf("Hide(%q) = %q, want %q", value, got, want)
		}
	}
}
