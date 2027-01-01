package aliases

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

type alias struct {
	ID          uuid.UUID
	Kind        coreapi.AliasKind
	Search      []byte
	Shown       string
	Sealed      []byte
	Client      uuid.UUID
	Office      uuid.UUID
	State       coreapi.AliasState
	Proved      bool
	Reason      *string
	PausedUntil *day.Date
	Wide        bool
	MadeAt      time.Time
	Version     int
	Listed      *coreapi.AliasListedState
	Why         *string
	ToldAt      *time.Time
	ComparedAt  *time.Time
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]alias, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.kind, a.search, a.shown, a.sealed, a.client_id, a.office_id, a.state, a.proved, a.reason, a.paused_until, a.wide, a.made_at, a.version, l.state, l.why, l.told_at, l.compared_at
		FROM aliases.alias a LEFT JOIN aliases.listed l ON l.alias_id = a.id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[alias])
}

func one(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (*alias, error) {
	list, err := read(ctx, q, `WHERE a.id = $1 `+lock, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// madeADay is how many new aliases one client gets in a day.
const madeADay = 10

const locked = `FOR UPDATE OF a`

// held reads an alias for a change. A client sees only the own ones.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int, client *uuid.UUID) (*alias, error) {
	a, err := one(ctx, tx, id, locked)
	switch {
	case err != nil:
		return nil, err
	case a == nil || client != nil && a.Client != *client:
		return nil, record.NotFound
	case a.Version != version:
		return nil, record.Changed
	case a.State == coreapi.AliasDeleted:
		return nil, errGone
	}
	return a, reach.Check(ctx, a.Office)
}

func each(ctx context.Context, tx pgx.Tx, client uuid.UUID, work func(alias) error) error {
	list, err := read(ctx, tx, `WHERE a.client_id = $1 AND a.state <> 'deleted' ORDER BY a.id `+locked, client)
	if err != nil {
		return err
	}
	for _, a := range list {
		if err := work(a); err != nil {
			return err
		}
	}
	return nil
}

func targets(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID][]coreapi.AliasAccount, error) {
	rows, err := q.Query(ctx, `SELECT alias_id, currency, account_id FROM aliases.target WHERE alias_id = ANY($1) ORDER BY alias_id, place`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]coreapi.AliasAccount{}
	var about []uuid.UUID
	var id, account uuid.UUID
	var currency string
	if _, err := pgx.ForEachRow(rows, []any{&id, &currency, &account}, func() error {
		out[id], about = append(out[id], coreapi.AliasAccount{Currency: currency, Account: coreapi.CounterParty{Id: account}}), append(about, account)
		return nil
	}); err != nil {
		return nil, err
	}
	named, err := accounts.Parties(ctx, q, about)
	for _, list := range out {
		for n := range list {
			list[n].Account = named[list[n].Account.Id]
		}
	}
	return out, err
}

func show(ctx context.Context, q database.Querier, list []alias) ([]coreapi.Alias, error) {
	var ids, who, offices []uuid.UUID
	for _, a := range list {
		ids, who, offices = append(ids, a.ID), append(who, a.Client), append(offices, a.Office)
	}
	to, err := targets(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	out := make([]coreapi.Alias, len(list))
	for n, a := range list {
		out[n] = coreapi.Alias{Id: a.ID, Version: a.Version, Kind: a.Kind, Shown: a.Shown, Client: coreapi.Named{Id: a.Client, Name: names[a.Client]}, Office: coreapi.Named{Id: a.Office, Name: at[a.Office]}, State: a.State, Proved: a.Proved,
			Reason: a.Reason, PausedUntil: a.PausedUntil, Accounts: to[a.ID], Wide: a.Wide, MadeAt: a.MadeAt}
		if out[n].Accounts == nil {
			out[n].Accounts = []coreapi.AliasAccount{}
		}
		if a.Listed != nil {
			out[n].Listed = &coreapi.AliasListed{State: *a.Listed, Why: a.Why, ToldAt: a.ToldAt, ComparedAt: a.ComparedAt}
		}
	}
	return out, err
}

// List gives aliases, the newest first. A text is a whole alias, the beginning
// of a chosen name, or the name of a client.
func List(ctx context.Context, q database.Querier, k *personal.Keys, p coreapi.ListAliasesParams) (out coreapi.AliasList, err error) {
	where, args := `WHERE ($1::uuid[] IS NULL OR a.office_id = ANY($1))`, []any{reach.List(ctx)}
	and := func(sql string, values ...any) {
		for n, v := range values {
			args = append(args, v)
			sql = strings.ReplaceAll(sql, "?"+strconv.Itoa(n+1), "$"+strconv.Itoa(len(args)))
		}
		where += " AND " + sql
	}
	if p.State != nil {
		and(`a.state = ?1`, *p.State)
	} else {
		and(`a.state <> 'deleted'`)
	}
	if p.Kind != nil {
		and(`a.kind = ?1`, *p.Kind)
	}
	if p.Client != nil {
		and(`a.client_id = ?1`, *p.Client)
	}
	if p.Listed != nil {
		and(`l.state = ?1`, *p.Listed)
	}
	if p.Text != nil && strings.TrimSpace(*p.Text) != "" {
		meant, err := guesses(ctx, q, *p.Text)
		if err != nil {
			return out, err
		}
		var keys [][]byte
		for _, v := range meant {
			keys = append(keys, v.search(k))
		}
		who, err := clients.Named(ctx, q, *p.Text, 200)
		if err != nil {
			return out, err
		}
		and(`(a.search = ANY(?1) OR a.client_id = ANY(?2) OR a.sealed IS NULL AND starts_with(a.shown, ?3))`, keys, who, strings.ToLower(strings.TrimSpace(*p.Text)))
	}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if before != nil {
		and(`a.id < ?1`, *before)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+` ORDER BY a.id DESC LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].ID}.Text()
	}
	out.Items, err = show(ctx, q, list)
	return out, err
}

func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.AliasFull, err error) {
	a, err := one(ctx, q, id, "")
	if err == nil && a == nil {
		err = record.NotFound
	}
	if err == nil {
		err = reach.Check(ctx, a.Office)
	}
	if err != nil {
		return out, err
	}
	list, err := show(ctx, q, []alias{*a})
	if err != nil {
		return out, err
	}
	out.Alias = list[0]
	rows, err := q.Query(ctx, `SELECT uuid_extract_timestamp(id), what, about, by_client FROM aliases.step WHERE alias_id = $1 ORDER BY id DESC LIMIT 200`, id)
	if err != nil {
		return out, err
	}
	out.Steps, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.AliasStep, err error) {
		return s, r.Scan(&s.At, &s.What, &s.About, &s.ByClient)
	})
	return out, err
}

func step(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, what coreapi.AliasStepWhat, about string) error {
	key, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO aliases.step (id, alias_id, what, about, by_client, day, change_id) VALUES ($1, $2, $3, nullif($4, ''), $5, $6, $7)`, key, id, what, about, c.Actor.Kind == change.Client, c.BusinessDate, c.ID)
	return err
}

var byConstraint = map[string]error{"alias_once": errUsed}

// told is an alias as the audit trail and the second person read it.
func (a alias) told(ctx context.Context, q database.Querier) (map[string]any, error) {
	to, err := targets(ctx, q, []uuid.UUID{a.ID})
	if err != nil {
		return nil, err
	}
	names, err := clients.Names(ctx, q, []uuid.UUID{a.Client})
	var pays []string
	for _, t := range to[a.ID] {
		pays = append(pays, t.Currency+" "+t.Account.Number)
	}
	out := map[string]any{"name": a.Shown, "kind": string(a.Kind), "client": names[a.Client], "state": string(a.State), "pays into": pays, "other banks find it": a.Wide}
	if a.Reason != nil {
		out["reason"] = *a.Reason
	}
	return out, err
}

// changes writes the line of the audit trail around a change, and sees what the
// national list should hear of it.
func changes(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, before *alias, write func() error, then ...func() error) error {
	l := audit.Line{Record: Record, ID: id}
	if before != nil {
		old, err := before.told(ctx, tx)
		if err != nil {
			return err
		}
		l.Old, l.Office = old, before.Office
	}
	if err := write(); err != nil {
		if e := byConstraint[database.Constraint(err)]; e != nil {
			return e
		}
		return err
	}
	a, err := one(ctx, tx, id, "")
	if err != nil {
		return err
	}
	if l.New, err = a.told(ctx, tx); err != nil {
		return err
	}
	l.Office = a.Office
	if err := audit.Changed(ctx, tx, c, l); err != nil {
		return err
	}
	if err := a.tellsList(ctx, tx); err != nil {
		return err
	}
	for _, more := range then {
		if err := more(); err != nil {
			return err
		}
	}
	return events.Append(ctx, tx, c, Record+".saved", 1, record.Event{ID: &id, Version: a.Version})
}

// goals checks the accounts that an alias is to pay into: of this client, in
// use, and one for each currency.
func goals(ctx context.Context, q database.Querier, client uuid.UUID, ids []uuid.UUID, alone bool) ([]accounts.Brief, error) {
	var own []accounts.Brief
	var err error
	if alone { // in the app an account with a second owner does not exist
		own, err = accounts.Alone(ctx, q, client)
	} else {
		own, err = accounts.Savings(ctx, q, client)
	}
	if err != nil {
		return nil, err
	}
	out, seen := make([]accounts.Brief, len(ids)), map[string]bool{}
	for n, id := range ids {
		at := slices.IndexFunc(own, func(b accounts.Brief) bool { return b.ID == id })
		field := fmt.Sprintf("accounts.%d", n)
		if at < 0 {
			return nil, httpapi.Wrong(field, "account_not_own", "this is no savings account in use of this client")
		}
		if out[n] = own[at]; seen[out[n].Currency] {
			return nil, httpapi.Wrong(field, "currency_twice", "an alias pays into one account for each currency")
		}
		seen[out[n].Currency] = true
	}
	return out, nil
}

func put(ctx context.Context, tx pgx.Tx, id uuid.UUID, to []accounts.Brief) error {
	if _, err := tx.Exec(ctx, `DELETE FROM aliases.target WHERE alias_id = $1`, id); err != nil {
		return err
	}
	for n, b := range to {
		if _, err := tx.Exec(ctx, `INSERT INTO aliases.target (alias_id, currency, account_id, place) VALUES ($1, $2, $3, $4)`, id, b.Currency, b.ID, n); err != nil {
			return err
		}
	}
	return nil
}

// Save gives a client a new alias, or says where an alias pays from now on.
func Save(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.AliasInput) (int, error) {
	own := c.Actor.Kind == change.Client
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	r, err := Rule(ctx, tx)
	if err != nil {
		return 0, err
	}
	known, err := clients.Shorts(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	who, there := known[in.ClientId]
	if !there {
		return 0, httpapi.Wrong("client_id", "client_unknown", "there is no such client")
	}
	if err := reach.Check(ctx, who.Office); err != nil {
		return 0, err
	}
	if who.Status != coreapi.ClientActive {
		return 0, errClient
	}
	if in.Wide && !ofKind(r, in.Kind).Wide {
		return 0, httpapi.Wrong("wide", "alias_not_wide", "the national list does not get this kind of alias")
	}
	to, err := goals(ctx, tx, in.ClientId, in.Accounts, own)
	if err != nil {
		return 0, err
	}
	if in.Version == 0 {
		return 1, add(ctx, tx, k, c, r, id, in, who, to)
	}
	var client *uuid.UUID
	if own {
		client = &in.ClientId
	}
	a, err := held(ctx, tx, id, in.Version, client)
	if err != nil {
		return 0, err
	}
	if a.Client != in.ClientId || a.Kind != in.Kind {
		return 0, record.Changed
	}
	was, err := targets(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return 0, err
	}
	same := slices.EqualFunc(was[id], to, func(x coreapi.AliasAccount, b accounts.Brief) bool { return x.Account.Id == b.ID })
	if !same {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM aliases.step WHERE alias_id = $1 AND what = 'accounts' AND day = $2`, id, c.BusinessDate).Scan(&n); err != nil {
			return 0, err
		}
		if n >= r.Changes {
			return 0, errChanges
		}
	}
	return in.Version + 1, changes(ctx, tx, c, id, a, func() error {
		if !same {
			if err := errors.Join(put(ctx, tx, id, to), step(ctx, tx, c, id, coreapi.AliasAccounts, to[0].Currency+" "+to[0].Number)); err != nil {
				return err
			}
		}
		if in.Wide != a.Wide {
			what := coreapi.AliasWide
			if !in.Wide {
				what = coreapi.AliasNotWide
			}
			if err := step(ctx, tx, c, id, what, ""); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE aliases.alias SET wide = $2, wide_at = CASE WHEN NOT $2 THEN NULL WHEN wide THEN wide_at ELSE now() END, version = version + 1, change_id = $3 WHERE id = $1`, id, in.Wide, c.ID)
		return err
	})
}

func add(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, r coreapi.AliasRule, id uuid.UUID, in coreapi.AliasInput, who clients.Short, to []accounts.Brief) error {
	rule := ofKind(r, in.Kind)
	if !rule.Allowed {
		return errOff
	}
	text := ""
	if in.Value != nil {
		text = *in.Value
	}
	v, err := reads(ctx, tx, k, r, in.Kind, text, in.ClientId, who, c.BusinessDate)
	if err != nil {
		return err
	}
	// Two requests for one client count one after the other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310108, hashtext($1::text))`, in.ClientId.String()); err != nil {
		return err
	}
	search := v.search(k)
	var mine, today int
	var used, rests, twice bool
	if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM aliases.alias WHERE client_id = $1 AND kind = $2 AND state <> 'deleted'),
			(SELECT count(*) FROM aliases.alias a JOIN aliases.step s ON s.alias_id = a.id AND s.what = 'made' AND s.day = $4 WHERE a.client_id = $1),
			EXISTS (SELECT FROM aliases.alias WHERE kind = $2 AND search = $3 AND (state IN ('active', 'paused') OR state = 'waiting' AND client_id = $1)),
			EXISTS (SELECT FROM aliases.alias WHERE kind = $2 AND search = $3 AND state = 'deleted' AND client_id <> $1 AND deleted_on > $4::date - $5::integer),
			$2 = 'qr' AND EXISTS (SELECT FROM aliases.alias a JOIN aliases.target t ON t.alias_id = a.id WHERE a.kind = 'qr' AND a.state <> 'deleted' AND t.account_id = $6)`,
		in.ClientId, in.Kind, search, c.BusinessDate, r.FreeDays, to[0].ID).Scan(&mine, &today, &used, &rests, &twice); err != nil {
		return err
	}
	switch {
	case used:
		return errUsed
	case rests:
		return errRests
	case twice:
		return httpapi.Wrong("accounts.0", "alias_qr_there", "this account has a QR code already")
	case today >= madeADay: // or somebody could send codes to a stranger all day
		return errToday
	case mine >= rule.Most:
		return errMost
	}
	state := coreapi.AliasActive
	proved := in.Kind != coreapi.AliasPhone && in.Kind != coreapi.AliasEmail
	if !proved {
		state = coreapi.AliasWaiting
	}
	var sealed []byte
	if v.sealed() {
		if sealed, err = k.Seal(place, id.String(), personal.New(v.value)); err != nil {
			return err
		}
	}
	return changes(ctx, tx, c, id, nil, func() error {
		if _, err := tx.Exec(ctx, `INSERT INTO aliases.alias (id, kind, search, shown, sealed, client_id, office_id, state, proved, wide, wide_at, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, CASE WHEN $10 THEN now() END, 1, $11)`,
			id, in.Kind, search, v.shown(), sealed, in.ClientId, who.Office, state, proved, in.Wide, c.ID); err != nil {
			if database.Constraint(err) == "alias_pkey" {
				return record.Changed
			}
			return err
		}
		return errors.Join(put(ctx, tx, id, to), step(ctx, tx, c, id, coreapi.AliasMade, to[0].Currency+" "+to[0].Number))
	})
}

// to brings an alias into another state.
func (a alias) to(ctx context.Context, tx pgx.Tx, c change.Record, state coreapi.AliasState, reason string, until *day.Date, proveAgain bool) error {
	what := map[coreapi.AliasState]coreapi.AliasStepWhat{coreapi.AliasActive: coreapi.AliasOpened, coreapi.AliasWaiting: coreapi.AliasOpened, coreapi.AliasPaused: coreapi.AliasStopped, coreapi.AliasDeleted: coreapi.AliasGone}[state]
	return changes(ctx, tx, c, a.ID, &a, func() error {
		if _, err := tx.Exec(ctx, `UPDATE aliases.alias SET state = $2, reason = nullif($3, ''), paused_until = $4, proved = proved AND NOT $5, deleted_on = CASE WHEN $2 = 'deleted' THEN $6::date END, version = version + 1, change_id = $7 WHERE id = $1`,
			a.ID, state, reason, until, proveAgain, c.BusinessDate, c.ID); err != nil {
			return err
		}
		return step(ctx, tx, c, a.ID, what, reason)
	})
}

// SetState pauses, opens or deletes. What was never proved again waits for its
// proof when it is opened.
func SetState(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AliasStateInput, client *uuid.UUID) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	a, err := held(ctx, tx, id, in.Version, client)
	if err != nil {
		return 0, err
	}
	to := coreapi.AliasState(in.State)
	switch {
	case to == coreapi.AliasActive && a.State != coreapi.AliasPaused, to == coreapi.AliasPaused && a.State != coreapi.AliasActive:
		return 0, record.Changed
	case to == coreapi.AliasActive && client != nil && a.PausedUntil != nil && c.BusinessDate.Before(*a.PausedUntil):
		return 0, errPaused
	case to == coreapi.AliasActive && !a.Proved:
		to = coreapi.AliasWaiting
	}
	return in.Version + 1, a.to(ctx, tx, c, to, in.Reason, nil, false)
}

// called pauses what pays a client whose phone number is another one now: a
// thief who got the number, or the next owner of the old one, gets nothing.
func called(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, client uuid.UUID) error {
	r, err := Rule(ctx, tx)
	if err != nil {
		return err
	}
	until := c.BusinessDate.Add(r.PauseDays)
	return each(ctx, tx, client, func(a alias) error {
		if a.State == coreapi.AliasWaiting {
			return nil
		}
		return a.to(ctx, tx, c, coreapi.AliasPaused, "the phone number of the client changed", &until, a.Kind == coreapi.AliasPhone)
	})
}

// SendCode sends the code that proves a phone or an email.
func (m *Module) SendCode(ctx context.Context, i *program.Institution, id uuid.UUID, client *uuid.UUID) (out coreapi.AliasCodeSent, err error) {
	a, err := waiting(ctx, i.Pool, id, client, "")
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	to, err := k.Open(ctx, place, id.String(), a.Sealed)
	if err != nil {
		return out, err
	}
	_, _, language, err := clients.Contact(ctx, i.Pool, k, a.Client)
	if err != nil {
		return out, err
	}
	// Each alias has its own code: one for a phone never proves another.
	who, send := access.Person{Kind: change.Client, ID: a.ID}, access.SendCode
	if a.Kind == coreapi.AliasEmail {
		send = access.SendCodeByEmail
	}
	sent, err := send(ctx, m.Messages, i, who, access.AliasCode, to, language)
	switch {
	case errors.Is(err, access.ErrTooManyCodes):
		return out, errCodes
	case err != nil:
		return out, errors.Join(err, errSending)
	}
	out.Until = sent.EndsAt.UTC().Truncate(time.Second)
	if sent.TestCode != "" {
		out.TestCode = &sent.TestCode
	}
	return out, nil
}

func waiting(ctx context.Context, q database.Querier, id uuid.UUID, client *uuid.UUID, lock string) (*alias, error) {
	a, err := one(ctx, q, id, lock)
	switch {
	case err != nil:
		return nil, err
	case a == nil || client != nil && a.Client != *client:
		return nil, record.NotFound
	case a.State != coreapi.AliasWaiting:
		return nil, errProve
	}
	return a, reach.Check(ctx, a.Office)
}

// Prove opens an alias with the code that only its owner has.
func Prove(ctx context.Context, i *program.Institution, id uuid.UUID, client *uuid.UUID, code string) error {
	if _, err := waiting(ctx, i.Pool, id, client, ""); err != nil {
		return err
	}
	err := access.CheckCode(ctx, i, access.Person{Kind: change.Client, ID: id}, strings.ReplaceAll(strings.TrimSpace(code), " ", ""), func(tx pgx.Tx) error {
		a, err := waiting(ctx, tx, id, client, locked)
		if err != nil {
			return err
		}
		on, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		c, err := change.Direct(ctx, tx, OwnProve, change.Actor{Kind: change.Client, ID: a.Client, Origin: "code for an alias"}, on, change.OwnAccount)
		if err != nil {
			return err
		}
		return changes(ctx, tx, c, id, a, func() error {
			if _, err := tx.Exec(ctx, `UPDATE aliases.alias SET state = 'active', proved = true, reason = NULL, paused_until = NULL, version = version + 1, change_id = $2 WHERE id = $1`, id, c.ID); err != nil {
				return err
			}
			return step(ctx, tx, c, id, coreapi.AliasProved, "")
		})
	}, access.AliasCode)
	if errors.Is(err, access.ErrCodeWrong) || errors.Is(err, access.ErrCodeStopped) {
		return errCode
	}
	return err
}
