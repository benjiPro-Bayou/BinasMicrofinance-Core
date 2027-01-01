package secrets

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/vault"
)

type key struct {
	name     string
	text     string
	protects string
}

func (k key) inVault(institution string) string {
	who, what, _ := strings.Cut(k.name, "-")
	return who + "-" + institution + "-" + what
}

var keys = []key{
	{"core-data", "Personal data", "ID numbers, phones, bank accounts and requests that wait"},
	{"message-data", "Messages", "Phone numbers, addresses and texts on their way"},
	{"core-audit", "Audit trail", "The signature under the audit trail"},
}

// Keys says how old the encryption keys are.
func Keys(ctx context.Context, i *program.Institution) ([]coreapi.VaultKey, error) {
	rows, err := i.Pool.Query(ctx, `SELECT name FROM secrets.work WHERE what = 'key' AND done_at IS NULL`)
	if err != nil {
		return nil, err
	}
	busy, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	list := []coreapi.VaultKey{}
	for _, k := range keys {
		s, err := i.Vault.KeyState(ctx, k.inVault(i.Code))
		var no *vault.Refused
		if errors.As(err, &no) && no.Status == http.StatusNotFound { // this copy has no such program
			continue
		}
		if errors.Is(err, vault.ErrUnreachable) {
			return nil, Away
		}
		if err != nil {
			return nil, err
		}
		one := coreapi.VaultKey{Name: coreapi.VaultKeyName(k.name), Text: k.text, Protects: k.protects, Version: s.Version, RotatedAt: s.Made, Busy: slices.Contains(busy, k.name)}
		if days := int(s.Every / (24 * time.Hour)); days > 0 {
			one.EveryDays = &days
		}
		list = append(list, one)
	}
	return list, nil
}

// Rotate asks for a new version of an encryption key. The background work
// does it, because the Vault cannot take it back.
func Rotate(ctx context.Context, tx pgx.Tx, c change.Record, name coreapi.VaultKeyName) error {
	if !slices.ContainsFunc(keys, func(k key) bool { return k.name == string(name) }) {
		return record.NotFound
	}
	if err := ask(ctx, tx, c, "key", string(name)); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: keyRecord, New: map[string]string{"name": string(name)}})
}

// State is how the Vault itself is doing.
func State(ctx context.Context, i *program.Institution) (coreapi.Vault, error) {
	contact := i.Vault.Contact().UTC()
	v := coreapi.Vault{GraceMinutes: int(i.Vault.Grace() / time.Minute), AnsweredAt: contact, MoneyStopped: i.Vault.MoneyAllowed() != nil, Programs: []coreapi.VaultProgram{}}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	h, err := i.Vault.Health(short)
	if err != nil || h.Sealed {
		if err == nil || errors.Is(err, vault.ErrUnreachable) {
			v.State = coreapi.VaultStateAway
			if h.Sealed {
				v.State = coreapi.VaultStateClosed
			}
			return v, nil
		}
		return v, err
	}
	v.State, v.Version, v.KeyParts, v.KeyNeeded = coreapi.VaultStateOpen, &h.Version, &h.Parts, &h.Needed
	at, there, err := i.Vault.BackupAt(short)
	if err != nil {
		return v, err
	}
	if there {
		v.BackupAt = &at
	}
	for _, name := range []string{"core", "message", "report", "partner"} {
		a, there, err := i.Vault.Access(short, name+"-"+i.Code+"-app")
		if err != nil {
			return v, err
		}
		if there {
			v.Programs = append(v.Programs, coreapi.VaultProgram{Name: name, May: words(a.Rules, i.Code), SessionMinutes: int(a.Session / time.Minute), OnlyKnownAddresses: a.Bound})
		}
	}
	return v, nil
}

// words turns a policy into sentences. What has no sentence is shown as it is
// written, so nothing is left out.
func words(rules []vault.Rule, institution string) []string {
	list := []string{}
	for _, r := range rules {
		may := strings.Join(r.May, ", ")
		text := said[strings.ReplaceAll(r.Path, institution, "*")+" "+may]
		if text == "" {
			text = r.Path + ": " + may
		}
		if !slices.Contains(list, text) {
			list = append(list, text)
		}
	}
	return list
}

var said = map[string]string{
	"database/creds/core-*-app read":                  "Gets a new database password every hour",
	"database/creds/message-*-app read":               "Gets a new database password every hour",
	"database/creds/report-*-app read":                "Gets a new database password every hour, only to read reports",
	"database/creds/partner-*-app read":               "Gets a new database password every hour",
	"transit/decrypt/partner-*-data update":           "Opens and closes messages to partners",
	"transit/datakey/plaintext/partner-*-data update": "Opens and closes messages to partners",
	"secret/data/partner-*/* create":                  "Adds secrets of partners, and cannot read them",
	"secret/data/partner-*/* read":                    "Reads the secrets of partners",
	"secret/metadata/partner-*/* read, delete":        "Sees the dates of secrets and takes old ones out",
	"secret/data/inside-*/core-client read, update":   "Changes the keys between the programs",
	"secret/data/inside-*/core-partner read, update":  "Changes the keys between the programs",
	"secret/data/inside-*/core-partner read":          "Reads the key between it and the core",
	"sys/policies/acl/partner-*-app read":             "Reads this list",
	"auth/approle/role/partner-*-app read":            "Reads this list",
	"transit/decrypt/core-*-data update":              "Opens and closes personal data",
	"transit/datakey/plaintext/core-*-data update":    "Opens and closes personal data",
	"transit/decrypt/message-*-data update":           "Opens and closes messages",
	"transit/datakey/plaintext/message-*-data update": "Opens and closes messages",
	"transit/sign/core-*-audit update":                "Signs the audit trail",
	"transit/keys/core-*-audit read":                  "Checks the signature of the audit trail",
	"secret/data/core-*/* create, read":               "Reads its own secrets and adds new ones",
	"secret/data/message-*/* create":                  "Adds secrets of the message program, and cannot read them",
	"secret/data/message-*/* read":                    "Reads its own secrets",
	"secret/metadata/core-*/* read, delete":           "Sees the dates of secrets and takes old ones out",
	"secret/metadata/message-*/* read, delete":        "Sees the dates of secrets and takes old ones out",
	"secret/metadata/inside-*/* read":                 "Sees the dates of secrets and takes old ones out",
	"secret/data/inside-*/core-message read, update":  "Changes the keys between the programs",
	"secret/data/inside-*/core-report read, update":   "Changes the keys between the programs",
	"secret/data/inside-*/core-message read":          "Reads the key between it and the core",
	"secret/data/inside-*/core-report read":           "Reads the key between it and the core",
	"transit/keys/core-*-data read":                   "Makes new versions of the encryption keys, and never sees them",
	"transit/keys/message-*-data read":                "Makes new versions of the encryption keys, and never sees them",
	"transit/keys/partner-*-data read":                "Makes new versions of the encryption keys, and never sees them",
	"transit/keys/partner-*-data/rotate update":       "Makes new versions of the encryption keys, and never sees them",
	"transit/keys/core-*-data/rotate update":          "Makes new versions of the encryption keys, and never sees them",
	"transit/keys/core-*-audit/rotate update":         "Makes new versions of the encryption keys, and never sees them",
	"transit/keys/message-*-data/rotate update":       "Makes new versions of the encryption keys, and never sees them",
	"sys/policies/acl/core-*-app read":                "Reads this list",
	"sys/policies/acl/message-*-app read":             "Reads this list",
	"sys/policies/acl/report-*-app read":              "Reads this list",
	"auth/approle/role/core-*-app read":               "Reads this list",
	"auth/approle/role/message-*-app read":            "Reads this list",
	"auth/approle/role/report-*-app read":             "Reads this list",
	"secret/data/system/vault-backup read":            "Sees when the last backup was made",
}
