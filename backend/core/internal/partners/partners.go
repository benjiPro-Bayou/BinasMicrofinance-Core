// Package partners keeps the banks, switches, mobile money companies and
// billers with which the institution exchanges payments, and what is set for
// each: how we reach it, its messages, where its money is booked, limits and
// fees. Passwords and keys are not here; they live in the Vault.
package partners

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	Record         = "partners.partner"
	SettingsRecord = "partners.settings"
	BankRecord     = "partners.bank"
	ChoiceRecord   = "partners.choice"
	RunRecord      = "partners.run"
)

// Actions that are used by name.
const (
	StopPartner action.Name = "partners.partner.stop"
	OpenService action.Name = "partners.service.open"
)

func Actions() []action.Definition {
	see := []action.Name{"organisation.country.view", "organisation.currency.view", "partners.partner.view"}
	return []action.Definition{
		{Name: "partners.partner.view", Kind: action.View, Text: "See partners for payments and their settings"},
		{Name: "partners.partner.save", Kind: action.Change, Text: "Add a partner for payments or change who it is", Needs: see},
		{Name: "partners.settings.save", Kind: action.Change, Text: "Change the connection, services, limits and fees of a partner", Needs: append(see, "ledger.account.view")},
		{Name: "partners.test.run", Kind: action.View, Text: "Run tests with a partner, where no money moves", Needs: see},
		{Name: "partners.partner.start", Kind: action.Change, Text: "Let real payments go through a partner", Needs: see},
		{Name: StopPartner, Kind: action.Change, Check: action.Afterwards, Text: "Stop a partner at once"},
		{Name: OpenService, Kind: action.Change, Text: "Open a service of a partner again after failures", Needs: see},
		{Name: "partners.message.view", Kind: action.View, Text: "See the messages to partners, with hidden names", Needs: see},
		{Name: "partners.bank.view", Kind: action.View, Text: "See the banks and wallets that clients can pay to"},
		{Name: "partners.bank.save", Kind: action.Change, Text: "Add or change a bank or wallet that clients can pay to", Needs: see},
		{Name: "partners.choice.view", Kind: action.View, Text: "See which partner is used for what", Needs: []action.Name{"partners.partner.view", "partners.bank.view"}},
		{Name: "partners.choice.save", Kind: action.Change, Text: "Choose which partner is used for what", Needs: []action.Name{"partners.partner.view", "partners.bank.view"}},
	}
}

var byConstraint = map[string]error{
	"partner_code":     httpapi.Wrong("code", "partner_code_used", "another partner has this code"),
	"partner_name":     httpapi.Wrong("name", "name_used", "another partner has this name"),
	"partner_contract": httpapi.Wrong("contract_until", "contract_order", "the contract ends before it begins"),
	"partner_pkey":     record.Changed,
	"bank_code":        httpapi.Wrong("code", "partner_code_used", "another bank or wallet has this code"),
	"bank_name":        httpapi.Wrong("name", "name_used", "another bank or wallet has this name"),
	"bank_pkey":        record.Changed,
	"choices_pkey":     record.Changed,
}

// Names gives the names of the records of this module among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM partners.partner WHERE id = ANY($1)
		UNION ALL SELECT id, name FROM partners.bank WHERE id = ANY($1)`, ids)
}

// counting are the settings that count at this moment.
const counting = `LEFT JOIN LATERAL (SELECT number, content FROM partners.settings WHERE partner_id = p.id AND starts_at <= now() ORDER BY number DESC LIMIT 1) s ON true`

func partners(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.Partner, error) {
	rows, err := q.Query(ctx, `SELECT p.id, p.version, p.code, p.name, p.type, p.country, p.contact_technical, p.contact_money, p.contract_from, p.contract_until, s.number, s.content,
			coalesce(r.version, 0), r.starts_at, r.stopped_at, r.stop_reason, coalesce(r.services_stopped, '{}'),
			CASE WHEN r.partner_id IS NULL THEN 'set_up' WHEN r.stopped_at IS NOT NULL THEN 'stopped' WHEN r.starts_at > now() THEN 'waits_for_start' ELSE 'on' END
		FROM partners.partner p LEFT JOIN partners.run r ON r.partner_id = p.id `+counting+` WHERE `+where+` ORDER BY lower(p.name)`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p coreapi.Partner, err error) {
		var content []byte
		if err := r.Scan(&p.Id, &p.Version, &p.Code, &p.Name, &p.Type, &p.Country, &p.ContactTechnical, &p.ContactMoney, &p.ContractFrom, &p.ContractUntil, &p.Settings, &content, &p.Run, &p.StartsAt, &p.StoppedAt, &p.StopReason, &p.ServicesStopped, &p.State); err != nil || content == nil {
			return p, err
		}
		var s coreapi.PartnerSettings
		if err := json.Unmarshal(content, &s); err != nil {
			return p, err
		}
		direction := directionOf(s.Services)
		p.Direction, p.Currency, p.Connection, p.Out, p.In = &direction, &s.Money.Currency, &s.Connection.Type, &s.Money.Out, &s.Money.In
		return p, nil
	})
}

func List(ctx context.Context, q database.Querier) ([]coreapi.Partner, error) {
	return partners(ctx, q, `true`)
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.Partner, error) {
	list, err := partners(ctx, q, `p.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Full gives a partner with the settings of one number, or with the newest.
func Full(ctx context.Context, q database.Querier, id uuid.UUID, number *int) (out coreapi.PartnerFull, err error) {
	p, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	if p == nil {
		return out, record.NotFound
	}
	out = coreapi.PartnerFull{Partner: *p}
	rows, err := q.Query(ctx, `SELECT number, starts_at, note, made_at FROM partners.settings WHERE partner_id = $1 ORDER BY number DESC`, id)
	if err != nil {
		return out, err
	}
	out.Versions, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (v coreapi.PartnerVersion, err error) {
		err = r.Scan(&v.Number, &v.StartsAt, &v.Note, &v.MadeAt)
		v.Now = p.Settings != nil && *p.Settings == v.Number
		return v, err
	})
	if err != nil {
		return out, err
	}
	if number == nil && len(out.Versions) > 0 {
		number = &out.Versions[0].Number
	}
	if number != nil {
		saved, err := settings(ctx, q, id, *number)
		if err != nil {
			return out, err
		}
		if saved == nil {
			return out, record.NotFound
		}
		out.Settings, out.SettingsNumber = &saved.Settings, number
	}
	out.Missing = missing(*p, out.Settings)
	out.Tests, err = tests(ctx, q, id, out.Settings)
	return out, err
}

// Save writes down who a partner is. Its code stands in the references of
// payments, so it stays.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PartnerInput) (int, error) {
	if err := errors.Join(record.NewID(id, in.Version), record.Texts(map[string]*string{"name": &in.Name, "contact_technical": &in.ContactTechnical, "contact_money": &in.ContactMoney})); err != nil {
		return 0, err
	}
	if err := knownCountry(ctx, tx, in.Country); err != nil {
		return 0, err
	}
	read := func() (*coreapi.Partner, error) { return one(ctx, tx, id) }
	if old, err := read(); err != nil {
		return 0, err
	} else if old != nil && old.Code != in.Code {
		return 0, httpapi.Wrong("code", "partner_code_fixed", "the code of a partner stays as it is")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, in.Version, byConstraint, read, func() error {
		return record.Write(ctx, tx, in.Version, `
			INSERT INTO partners.partner (id, code, name, type, country, contact_technical, contact_money, contract_from, contract_until, change_id, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 + 1)`, `
			UPDATE partners.partner SET name = $3, type = $4, country = $5, contact_technical = $6, contact_money = $7, contract_from = $8, contract_until = $9, change_id = $10, version = version + 1
			WHERE id = $1 AND code = $2 AND version = $11`,
			id, in.Code, in.Name, in.Type, in.Country, in.ContactTechnical, in.ContactMoney, in.ContractFrom, in.ContractUntil, c.ID)
	})
}

func knownCountry(ctx context.Context, q database.Querier, code string) error {
	_, err := organisation.CountryOf(ctx, q, code)
	var p httpapi.Problem
	if errors.As(err, &p) {
		return httpapi.Wrong("country", "country_unknown", "this country is not in the list of countries")
	}
	return err
}

// saved are settings as the audit trail shows them.
type saved struct {
	Number   int                     `json:"number"`
	StartsAt time.Time               `json:"starts_at"`
	Note     string                  `json:"note"`
	Settings coreapi.PartnerSettings `json:"settings"`
}

func settings(ctx context.Context, q database.Querier, id uuid.UUID, number int) (*saved, error) {
	var s saved
	var content []byte
	err := q.QueryRow(ctx, `SELECT number, starts_at, note, content FROM partners.settings WHERE partner_id = $1 AND number = $2`, id, number).Scan(&s.Number, &s.StartsAt, &s.Note, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, json.Unmarshal(content, &s.Settings)
}

// SaveSettings gives a partner new settings. Older ones stay, because payments
// on the way finish with them. live says that real money moves here.
func SaveSettings(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PartnerSettingsInput, live bool) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	if err := check(ctx, tx, &in.Settings, live); err != nil {
		return 0, err
	}
	// Two who change the same partner wait for each other.
	var newest int
	err := tx.QueryRow(ctx, `SELECT 0 FROM partners.partner WHERE id = $1 FOR UPDATE`, id).Scan(&newest)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, record.NotFound
	}
	if err != nil {
		return 0, err
	}
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(number), 0) FROM partners.settings WHERE partner_id = $1`, id).Scan(&newest); err != nil {
		return 0, err
	}
	if newest != in.Number {
		return 0, record.Changed
	}
	if err := tested(ctx, tx, id, in.Settings); err != nil {
		return 0, err
	}
	content, err := json.Marshal(in.Settings)
	if err != nil {
		return 0, err
	}
	now := in.Number
	return record.Save(ctx, tx, c, audit.Line{Record: SettingsRecord, ID: id}, in.Number, nil,
		func() (*saved, error) { return settings(ctx, tx, id, now) }, func() error {
			now++
			// A time that passed while the request waited means at once.
			_, err := tx.Exec(ctx, `INSERT INTO partners.settings (partner_id, number, starts_at, note, content, change_id)
				VALUES ($1, $2, greatest(now(), coalesce($3, now())), $4, $5, $6)`, id, now, in.StartsAt, in.Note, content, c.ID)
			return err
		})
}
