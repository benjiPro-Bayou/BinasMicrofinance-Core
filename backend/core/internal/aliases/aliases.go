// Package aliases keeps the short names with which clients are paid, such as a
// phone number or a chosen name, the extra numbers of an account, and the names
// that only the client sees.
package aliases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	Record      = "aliases.alias"
	ExtraRecord = "aliases.extra"
	ruleRecord  = "aliases.rule"
)

// What a client does in the app, and with a code that staff types in.
const (
	OwnSave  action.Name = "aliases.own.save"
	OwnProve action.Name = "aliases.own.prove"
)

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "accounts.account.view"}
	return []action.Definition{
		{Name: "aliases.alias.view", Kind: action.View, Text: "See the aliases of clients", Needs: see},
		{Name: "aliases.alias.save", Kind: action.Change, Text: "Give, change, pause and delete the alias of a client", Needs: append(see, "aliases.alias.view")},
		{Name: "aliases.alias.prove", Kind: action.View, Text: "Send a client the code for an alias and type it in", Needs: []action.Name{"aliases.alias.view"}},
		{Name: "aliases.search.view", Kind: action.View, Text: "Find who gets the money behind an alias"},
		{Name: "aliases.extra.view", Kind: action.View, Text: "See the extra numbers of an account", Needs: []action.Name{"accounts.account.view"}},
		{Name: "aliases.extra.save", Kind: action.Change, Text: "Give an account extra numbers", Needs: []action.Name{"aliases.extra.view"}},
		{Name: "aliases.rule.view", Kind: action.View, Text: "See the rules for aliases"},
		{Name: "aliases.rule.save", Kind: action.Change, Text: "Change the rules for aliases", Needs: []action.Name{"aliases.rule.view", "partners.partner.view"}},
		{Name: OwnSave, Kind: action.Guest, Text: "A client changes an own alias"},
		{Name: OwnProve, Kind: action.Guest, Text: "A client proves a phone or an email with a code"},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errUsed    = httpapi.Wrong("value", "alias_used", "somebody has this alias already")
	errRests   = httpapi.Wrong("value", "alias_rests", "somebody gave this alias back not long ago, so it is not free yet")
	errOff     = httpapi.Wrong("kind", "alias_kind_off", "this kind of alias is switched off")
	errMost    = httpapi.Wrong("kind", "alias_most", "this client has as many of them as the rules allow")
	errToday   = problem("alias_today", "this client got too many new aliases today")
	errChanges = problem("alias_changes", "the account of this alias was changed too often today")
	errGone    = problem("alias_gone", "this alias was deleted")
	errProve   = problem("alias_not_waiting", "nothing is to be proved here now")
	errPaused  = problem("alias_paused", "this alias is paused and cannot be opened yet")
	errNoProof = problem("alias_no_contact", "no code can be sent to this alias")
	errCodes   = problem("too_many_codes", "too many codes in one hour")
	errCode    = httpapi.Wrong("code", "code_wrong", "this code is wrong or too old")
	errSending = problem("code_not_sent", "the code cannot be sent at this moment")
	errClient  = problem("client_not_active", "this client is not active")
)

// Module holds what this module needs of others.
type Module struct {
	Messages *messages.Module
}

// Join takes the aliases of clients along who change, move or go.
func (m *Module) Join(c *clients.Module, a *accounts.Module) {
	c.Called = append(c.Called, called)
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, _ change.Record, client uuid.UUID, w clients.Way) error {
		_, err := tx.Exec(ctx, `UPDATE aliases.alias SET office_id = $2 WHERE client_id = $1`, client, w.To)
		return err
	})
	c.Closed = append(c.Closed, func(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID) error {
		return each(ctx, tx, client, func(a alias) error { return a.to(ctx, tx, c, coreapi.AliasDeleted, "the client is closed", nil, false) })
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		for _, sql := range []string{
			`UPDATE aliases.alias a SET client_id = c.id, office_id = c.office_id FROM (SELECT $2::uuid AS id, coalesce((SELECT office_id FROM aliases.alias WHERE client_id = $2 LIMIT 1), (SELECT office_id FROM aliases.alias WHERE client_id = $1 LIMIT 1)) AS office_id) c WHERE a.client_id = $1`,
			// What only the client saw stays with the record that goes on.
			`WITH gone AS (DELETE FROM aliases.own_name WHERE client_id = $1 RETURNING 1) SELECT $2::uuid, count(*) FROM gone`,
			`WITH gone AS (DELETE FROM aliases.receiver WHERE client_id = $1 RETURNING 1) SELECT $2::uuid, count(*) FROM gone`,
		} {
			if _, err := tx.Exec(ctx, sql, from, to); err != nil {
				return err
			}
		}
		return nil
	})
	a.Undone = append(a.Undone, func(ctx context.Context, tx pgx.Tx, _ change.Record, entry, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `DELETE FROM aliases.paid WHERE entry_id = $1`, entry)
		return err
	})
}

// The rules before anybody changed them.
func usual() coreapi.AliasRule {
	kind := func(k coreapi.AliasKind, on bool, most int, wide bool) coreapi.AliasKindRule {
		return coreapi.AliasKindRule{Kind: k, Allowed: on, Most: most, Wide: wide}
	}
	return coreapi.AliasRule{Kinds: []coreapi.AliasKindRule{kind(coreapi.AliasPhone, true, 2, true), kind(coreapi.AliasName, true, 3, false), kind(coreapi.AliasEmail, false, 1, true), kind(coreapi.AliasNationalId, false, 1, true),
		kind(coreapi.AliasMerchant, true, 5, true), kind(coreapi.AliasQr, true, 5, false)},
		Shortest: 5, Longest: 20, Dot: true, LetterFirst: true, Forbidden: []string{"admin", "bank", "binas", "support"}, Changes: 3, PauseDays: 7, FreeDays: 180, Shown: coreapi.ShowFirstName, SearchesClient: 30, SearchesStaff: 300}
}

// Rule gives the rules for aliases.
func Rule(ctx context.Context, q database.Querier) (r coreapi.AliasRule, err error) {
	var content []byte
	var version int
	err = q.QueryRow(ctx, `SELECT content, version FROM aliases.rule`).Scan(&content, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return usual(), nil
	}
	if err == nil {
		err = json.Unmarshal(content, &r)
	}
	r.Version = version
	return r, err
}

func ofKind(r coreapi.AliasRule, kind coreapi.AliasKind) coreapi.AliasKindRule {
	for _, k := range r.Kinds {
		if k.Kind == kind {
			return k
		}
	}
	return coreapi.AliasKindRule{Kind: kind}
}

func SaveRule(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.AliasRule) (int, error) {
	seen := map[coreapi.AliasKind]bool{}
	for _, k := range in.Kinds {
		seen[k.Kind] = true
	}
	if len(seen) != len(in.Kinds) {
		return 0, httpapi.Wrong("kinds", "field_wrong", "each kind stands here once")
	}
	if in.Longest < in.Shortest {
		return 0, httpapi.Wrong("longest", "field_wrong", "this cannot be less than the shortest")
	}
	for n, w := range in.Forbidden {
		in.Forbidden[n] = plainName(w)
		if in.Forbidden[n] == "" {
			return 0, httpapi.Wrong("forbidden", "field_wrong", "a word has letters or digits")
		}
	}
	slices.Sort(in.Forbidden)
	in.Forbidden = slices.Compact(in.Forbidden)
	partner := "none"
	if in.PartnerId != nil {
		w, err := partners.Of(ctx, tx, *in.PartnerId, 0)
		if err != nil {
			if errors.Is(err, record.NotFound) {
				err = httpapi.Wrong("partner_id", "partner_unknown", "there is no such partner")
			}
			return 0, err
		}
		for _, s := range []coreapi.PartnerServiceName{coreapi.ServiceAliasFind, coreapi.ServiceAliasAdd, coreapi.ServiceAliasRemove} {
			if partners.Service(w.Settings, s) == nil {
				return 0, httpapi.Wrong("partner_id", "partner_no_aliases", "this partner needs the services to find, add and remove an alias first")
			}
		}
		partner = w.Partner.Name
	}
	version := in.Version
	in.Version = 0
	content, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	saved, err := record.Save(ctx, tx, c, audit.Line{Record: ruleRecord}, version, map[string]error{"rule_pkey": record.Changed}, func() (*map[string]any, error) {
		r, err := Rule(ctx, tx)
		if err != nil || r.Version == 0 {
			return nil, err
		}
		told := map[string]any{"name": "Rules for aliases", "shortest": r.Shortest, "longest": r.Longest, "points": r.Dot, "begins with a letter": r.LetterFirst, "forbidden words": strings.Join(r.Forbidden, ", "), "changes of the account in a day": r.Changes,
			"days paused after a new phone number": r.PauseDays, "days until it is free again": r.FreeDays, "what a sender sees": r.Shown, "searches of a client in a day": r.SearchesClient, "searches of staff in a day": r.SearchesStaff, "national list": partner}
		for _, k := range r.Kinds {
			told[string(k.Kind)] = map[string]any{"allowed": k.Allowed, "most": k.Most, "national list": k.Wide}
		}
		return &told, nil
	}, func() error {
		return record.Write(ctx, tx, version, `INSERT INTO aliases.rule (content, change_id, version) VALUES ($1, $2, $3 + 1)`,
			`UPDATE aliases.rule SET content = $1, change_id = $2, version = version + 1 WHERE version = $3`, content, c.ID)
	})
	if err != nil {
		return 0, err
	}
	// The list hears of what it may have now, and of what it may not any more.
	_, err = tx.Exec(ctx, `UPDATE aliases.listed SET next_at = now(), tries = 0, state = 'waiting' WHERE state <> 'off'`)
	return saved, err
}
