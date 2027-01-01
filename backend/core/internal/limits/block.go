package limits

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// block stops all clients of some offices, or a group of them.
type block struct {
	id          uuid.UUID
	offices     []uuid.UUID
	who         coreapi.BlockWho
	product     *uuid.UUID
	clientLevel *int
	level       coreapi.BlockLevel
	reason      coreapi.LimitReason
	note        *string
	starts      time.Time
	ends        time.Time
	urgent      bool
	wanted      *time.Time
	pause       bool
	texts       map[string]string
	endReason   *string
	version     int
	change      uuid.UUID
	changed     *uuid.UUID
	state       coreapi.LimitState
	nearest     string
}

func blocks(ctx context.Context, q database.Querier, rest string, args ...any) ([]block, error) {
	rows, err := q.Query(ctx, `SELECT id, offices, who, product_id, client_level, level, reason, note, starts_at, ends_at, urgent, wanted_until, pause_penalties, texts, end_reason, version, change_id, changed_id, `+state("ends_at")+` FROM limits.block `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (b block, err error) {
		return b, r.Scan(&b.id, &b.offices, &b.who, &b.product, &b.clientLevel, &b.level, &b.reason, &b.note, &b.starts, &b.ends, &b.urgent, &b.wanted, &b.pause, &b.texts, &b.endReason, &b.version, &b.change, &b.changed, &b.state)
	})
}

// blocksOf gives the blocks that count for a client now. A block follows the
// branch of the client, also when the client goes to another one. Without a
// product, a block of one product counts for who has an account of it.
func blocksOf(ctx context.Context, q database.Querier, home, client uuid.UUID, h clients.Holder, product uuid.UUID) ([]block, error) {
	way, err := around(ctx, q, home)
	if err != nil {
		return nil, err
	}
	list, err := blocks(ctx, q, `b WHERE `+now+` AND offices && $1 AND NOT EXISTS (SELECT FROM limits.left_out o WHERE o.block_id = b.id AND o.client_id = $2 AND o.until_at IS NULL) ORDER BY ends_at DESC`, way, client)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, way)
	if err != nil {
		return nil, err
	}
	var out []block
	for _, b := range list {
		counts := true
		switch b.who {
		case coreapi.BlockCompanies:
			counts = h.Kind == coreapi.ClientCompanyKind
		case coreapi.BlockClientLevel:
			counts = h.Level == *b.clientLevel
		case coreapi.BlockProduct:
			if counts = product == *b.product; product == uuid.Nil {
				has, err := accounts.Has(ctx, q, client, []uuid.UUID{*b.product})
				if err != nil {
					return nil, err
				}
				counts = len(has) > 0
			}
		}
		if !counts {
			continue
		}
		for _, id := range way {
			if slices.Contains(b.offices, id) {
				b.nearest = names[id]
				break
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// help is the number that clients can call: the one of head office.
func help(ctx context.Context, q database.Querier) (string, error) {
	top, err := organisation.TopOffice(ctx, q)
	if err != nil {
		return "", err
	}
	o, err := organisation.Office(reach.Without(ctx), q, top)
	if err != nil || o.Details == nil || o.Details.Phone == nil {
		return "", err
	}
	return *o.Details.Phone, nil
}

// allTexts gives the text of a block in every language: the own one, or the
// usual one.
func (m *Module) allTexts(ctx context.Context, q database.Querier, level coreapi.BlockLevel, own map[string]string) ([]coreapi.BlockText, error) {
	usual, err := m.Texts(ctx, q, usualText+string(level))
	if err != nil {
		return nil, err
	}
	out := []coreapi.BlockText{}
	for _, t := range usual {
		if text, there := own[t.Language]; there {
			t.Text = text
		}
		out = append(out, t)
	}
	for language, text := range own {
		if !slices.ContainsFunc(out, func(t coreapi.BlockText) bool { return t.Language == language }) {
			out = append(out, coreapi.BlockText{Language: language, Text: text})
		}
	}
	slices.SortFunc(out, func(a, b coreapi.BlockText) int { return strings.Compare(a.Language, b.Language) })
	return out, nil
}

// in picks the text for a language, or the one of the main language.
func in(list []coreapi.BlockText, language, main string) string {
	for _, want := range []string{language, main} {
		for _, t := range list {
			if t.Language == want {
				return t.Text
			}
		}
	}
	return ""
}

// reads is the text of a block as a client reads it.
func (m *Module) reads(ctx context.Context, q database.Querier, b block, language string) (string, error) {
	write, err := m.reader(ctx, q, b)
	if err != nil {
		return "", err
	}
	return write(language), nil
}

func (m *Module) reader(ctx context.Context, q database.Querier, b block) (func(language string) string, error) {
	list, err := m.allTexts(ctx, q, b.level, b.texts)
	if err != nil {
		return nil, err
	}
	_, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return nil, err
	}
	until, err := when(ctx, q, b.ends)
	if err != nil {
		return nil, err
	}
	phone, err := help(ctx, q)
	if err != nil {
		return nil, err
	}
	fill := strings.NewReplacer("[until]", until, "[phone]", phone)
	return func(language string) string { return fill.Replace(in(list, language, main)) }, nil
}

var levelWords = map[coreapi.BlockLevel]string{coreapi.BlockServices: "No new services", coreapi.BlockMoney: "No money out", coreapi.BlockAccess: "No access"}

var firstRules = coreapi.BlockRules{Level: coreapi.BlockMoney, MostDays: 14, Urgent: true, UrgentHours: 4}

// Rules are what the institution decided for blocks.
func Rules(ctx context.Context, q database.Querier) (r coreapi.BlockRules, err error) {
	r = firstRules
	rows, err := q.Query(ctx, `SELECT version, content FROM limits.rule ORDER BY version DESC LIMIT 1`)
	if err != nil {
		return r, err
	}
	var version int
	_, err = pgx.ForEachRow(rows, []any{&version, &r}, func() error { r.Version = version; return nil })
	return r, err
}

func SaveRules(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.BlockRules) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310062)`); err != nil {
		return 0, err
	}
	before, err := Rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	if before.Version != in.Version {
		return 0, record.Changed
	}
	kept := func(r coreapi.BlockRules) map[string]any {
		return map[string]any{"name": "Rules for blocks", "proposed": levelWords[r.Level], "longest days": r.MostDays, "one person can start a block": r.Urgent, "it ends without a yes after hours": r.UrgentHours}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO limits.rule (version, content, change_id) VALUES ($1, $2, $3)`, in.Version+1, in, c.ID); err != nil {
		return 0, err
	}
	return in.Version + 1, audit.Changed(ctx, tx, c, audit.Line{Record: ruleRecord, Old: kept(before), New: kept(in)})
}

// blockForm checks the form of a block.
func (m *Module) blockForm(ctx context.Context, tx pgx.Tx, in coreapi.ClientBlockInput) (b block, names map[uuid.UUID]string, who string, err error) {
	if names, err = places(ctx, tx, in.Offices); err != nil {
		return b, nil, "", err
	}
	b = block{offices: in.Offices, who: in.Who, level: in.Level, reason: in.Reason, note: in.Note, pause: in.PausePenalties, version: 1, texts: map[string]string{}}
	who = "All clients"
	switch in.Who {
	case coreapi.BlockCompanies:
		who = "Companies"
	case coreapi.BlockProduct:
		if in.ProductId == nil {
			return b, nil, "", httpapi.Wrong("product_id", "field_missing", "choose the product")
		}
		known, err := products.Names(ctx, tx, []uuid.UUID{*in.ProductId})
		if err != nil {
			return b, nil, "", err
		}
		if known[*in.ProductId] == "" {
			return b, nil, "", httpapi.Wrong("product_id", "not_found", "choose the product")
		}
		b.product, who = in.ProductId, "Clients with "+known[*in.ProductId]
	case coreapi.BlockClientLevel:
		if in.ClientLevel == nil {
			return b, nil, "", httpapi.Wrong("client_level", "field_missing", "choose the level")
		}
		rules, err := clients.Rules(ctx, tx)
		if err != nil {
			return b, nil, "", err
		}
		b.clientLevel, who = in.ClientLevel, "Clients with the level "+rules.Levels[*in.ClientLevel-1].Name
	}
	if err := words("note", &b.note); err != nil {
		return b, nil, "", err
	}
	if err := explained(b.reason == coreapi.ReasonOther, b.note); err != nil {
		return b, nil, "", err
	}
	at, err := clock(ctx, tx)
	if err != nil {
		return b, nil, "", err
	}
	if b.starts, err = moments(at, in.StartsNow, in.StartsAt); err != nil {
		return b, nil, "", err
	}
	if err := long(ctx, tx, b.starts, in.EndsAt); err != nil {
		return b, nil, "", err
	}
	b.ends = in.EndsAt
	languages, _, _, err := organisation.Languages(ctx, tx)
	if err != nil {
		return b, nil, "", err
	}
	for n := range in.Texts {
		t, field := &in.Texts[n], fmt.Sprintf("texts.%d.text", n)
		if _, twice := b.texts[t.Language]; twice || !slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == t.Language }) {
			return b, nil, "", httpapi.Wrong(fmt.Sprintf("texts.%d.language", n), "language_wrong", "this language is there twice or no country uses it")
		}
		if err := record.Texts(map[string]*string{field: &t.Text}); err != nil {
			return b, nil, "", err
		}
		if !strings.Contains(t.Text, "[phone]") {
			return b, nil, "", httpapi.Wrong(field, "help_missing", "write [phone] where the help number belongs")
		}
		b.texts[t.Language] = t.Text
	}
	phone, err := help(ctx, tx)
	if err == nil && phone == "" {
		err = problem("help_missing", "head office has no phone number; clients need one to call for help")
	}
	return b, names, who, err
}

// long refuses an end that is over or too far away. More time needs a new
// approval.
func long(ctx context.Context, q database.Querier, starts, ends time.Time) error {
	rules, err := Rules(ctx, q)
	if err != nil {
		return err
	}
	switch {
	case !ends.After(starts):
		return httpapi.Wrong("ends_at", "date_order", "the end comes after the start")
	case ends.After(starts.AddDate(0, 0, rules.MostDays)):
		return httpapi.Wrong("ends_at", "too_long", fmt.Sprintf("a block lasts at most %d days; more time needs a new approval", rules.MostDays))
	}
	return nil
}

func (b block) kept(names map[uuid.UUID]string, who string, at func(time.Time) string) map[string]any {
	out := map[string]any{"name": listed(names, b.offices), "who": who, "what is stopped": levelWords[b.level], "reason": reasonWords[b.reason], "from": at(b.starts), "until": at(b.ends)}
	if b.note != nil {
		out["note"] = *b.note
	}
	if b.pause {
		out["penalties"] = "paused"
	}
	if b.wanted != nil {
		out["until, when it is confirmed"] = at(*b.wanted)
	}
	return out
}

// leaveOut writes who is not touched, and gives their names with the reasons.
func leaveOut(ctx context.Context, tx pgx.Tx, c change.Record, b block, list []coreapi.BlockLeftOut) ([]string, error) {
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.ClientId
	}
	who, err := clients.Shorts(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out, keep := []string{}, []uuid.UUID{}
	for n := range list {
		x, field := &list[n], fmt.Sprintf("left_out.%d.", n)
		if _, there := who[x.ClientId]; !there {
			return nil, httpapi.Wrong(field+"client_id", "not_found", "choose a client")
		}
		if slices.Contains(keep, x.ClientId) {
			return nil, httpapi.Wrong(field+"client_id", "row_twice", "the same client is there twice")
		}
		if err := record.Texts(map[string]*string{field + "reason": &x.Reason}); err != nil {
			return nil, err
		}
		way, err := around(ctx, tx, who[x.ClientId].Office)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(way, func(o uuid.UUID) bool { return slices.Contains(b.offices, o) }) {
			return nil, httpapi.Wrong(field+"client_id", "other_office", "this client belongs to another office, so the block does not count anyway")
		}
		keep, out = append(keep, x.ClientId), append(out, who[x.ClientId].Name+": "+x.Reason)
	}
	if _, err := tx.Exec(ctx, `UPDATE limits.left_out SET until_at = clock_timestamp() WHERE block_id = $1 AND until_at IS NULL AND NOT client_id = ANY($2)`, b.id, keep); err != nil {
		return nil, err
	}
	for _, x := range list {
		if _, err := tx.Exec(ctx, `INSERT INTO limits.left_out (block_id, client_id, reason, change_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, b.id, x.ClientId, x.Reason, c.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SaveBlock blocks clients. A person at a higher office decides. An urgent
// block of one person at head office works at once and ends early.
func (m *Module) SaveBlock(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, in coreapi.ClientBlockInput, urgent bool) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	b, names, who, err := m.blockForm(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	b.id = id
	if urgent {
		if err := onlyTop(ctx, tx); err != nil {
			return 0, err
		}
		rules, err := Rules(ctx, tx)
		if err != nil {
			return 0, err
		}
		if !rules.Urgent {
			return 0, problem("no_urgent", "no block starts with one person here; ask a second one")
		}
		if !in.StartsNow {
			return 0, httpapi.Wrong("starts_at", "field_wrong", "an urgent block starts at once")
		}
		b.urgent, b.wanted = true, new(time.Time)
		*b.wanted = b.ends
		if early := b.starts.Add(time.Duration(rules.UrgentHours) * time.Hour); early.Before(b.ends) {
			b.ends = early
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO limits.block (id, offices, who, product_id, client_level, level, reason, note, starts_at, ends_at, urgent, wanted_until, pause_penalties, texts, version, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 1, $15)`,
		id, b.offices, b.who, b.product, b.clientLevel, b.level, b.reason, b.note, b.starts, b.ends, b.urgent, b.wanted, b.pause, b.texts, c.ID); err != nil {
		return 0, err
	}
	left, err := leaveOut(ctx, tx, c, b, in.LeftOut)
	if err != nil {
		return 0, err
	}
	if in.Tell {
		if err := tells(ctx, tx, id, "block", b.starts); err != nil {
			return 0, err
		}
	}
	at, err := clockOf(ctx, tx)
	if err != nil {
		return 0, err
	}
	kept := b.kept(names, who, at)
	if len(left) > 0 {
		kept["left out"] = left
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: BlockRecord, ID: id, Office: place(b.offices), New: kept}); err != nil {
		return 0, err
	}
	if !c.Trial() {
		for _, o := range b.offices {
			if err := m.tellBelow(ctx, tx, keys, o, staffBlock, map[string]string{"office": names[o], "until": at(b.ends)}); err != nil {
				return 0, err
			}
		}
	}
	return 1, asksHigher(ctx, tx, c, b.offices...)
}

// confirmed is the answer of the second person to an urgent block.
func (m *Module) confirmed(ctx context.Context, tx pgx.Tx, c change.Record, b block, yes bool) error {
	if b.state == coreapi.LimitEnded {
		return nil // it ended by itself, and starts only again with a new one
	}
	at, err := clockOf(ctx, tx)
	if err != nil {
		return err
	}
	names, err := organisation.OfficeNames(ctx, tx, b.offices)
	if err != nil {
		return err
	}
	kept := map[string]any{"name": listed(names, b.offices)}
	if yes {
		kept["what"], kept["until"] = "confirmed", at(*b.wanted)
		_, err = tx.Exec(ctx, `UPDATE limits.block SET urgent = false, ends_at = wanted_until, version = version + 1 WHERE id = $1`, b.id)
	} else {
		kept["what"] = "ended, because the second person said no"
		_, err = tx.Exec(ctx, `UPDATE limits.block SET urgent = false, ends_at = clock_timestamp(), end_reason = 'The second person said no', changed_id = $2, version = version + 1 WHERE id = $1`, b.id, c.ID)
	}
	if err != nil {
		return err
	}
	return audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: BlockRecord, ID: b.id, Office: place(b.offices), New: kept})
}

// ChangeBlock gives a block another end, or leaves out other clients.
func (m *Module) ChangeBlock(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ClientBlockChange) (int, error) {
	list, err := blocks(ctx, tx, `WHERE id = $1 FOR UPDATE`, id)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, record.NotFound
	}
	b := list[0]
	for _, o := range b.offices {
		if err := reach.Check(ctx, o); err != nil {
			return 0, err
		}
	}
	switch {
	case b.version != in.Version:
		return 0, record.Changed
	case b.state == coreapi.LimitEnded:
		return 0, problem("over_already", "this is over already")
	case b.urgent:
		return 0, problem("not_confirmed", "a second person has to confirm this block first")
	}
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	at, err := clockOf(ctx, tx)
	if err != nil {
		return 0, err
	}
	now, err := clock(ctx, tx)
	if err != nil {
		return 0, err
	}
	was, err := leftOut(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	old, kept := map[string]any{"until": at(b.ends), "left out": was}, map[string]any{"reason": in.Reason}
	switch {
	case value(in.EndsNow):
		if b.starts.After(now) {
			now = b.starts // it never began
		}
		b.ends = now
		kept["what"] = "ended"
	case in.EndsAt != nil && !in.EndsAt.Equal(b.ends):
		from := now
		if b.starts.After(now) {
			from = b.starts
		}
		if err := long(ctx, tx, from, *in.EndsAt); err != nil {
			return 0, err
		}
		b.ends = *in.EndsAt
	}
	names, err := organisation.OfficeNames(ctx, tx, b.offices)
	if err != nil {
		return 0, err
	}
	left, err := leaveOut(ctx, tx, c, b, in.LeftOut)
	if err != nil {
		return 0, err
	}
	old["name"] = listed(names, b.offices)
	kept["name"], kept["until"], kept["left out"] = old["name"], at(b.ends), left
	if _, err := tx.Exec(ctx, `UPDATE limits.block SET ends_at = $2, end_reason = $3, changed_id = $4, version = version + 1 WHERE id = $1`, id, b.ends, in.Reason, c.ID); err != nil {
		return 0, err
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: BlockRecord, ID: id, Office: place(b.offices), Old: old, New: kept}); err != nil {
		return 0, err
	}
	return b.version + 1, asksHigher(ctx, tx, c, b.offices...)
}

type left struct {
	client uuid.UUID
	reason string
}

func leftList(ctx context.Context, q database.Querier, id uuid.UUID) ([]left, error) {
	rows, err := q.Query(ctx, `SELECT client_id, reason FROM limits.left_out WHERE block_id = $1 AND until_at IS NULL ORDER BY from_at, client_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l left, err error) { return l, r.Scan(&l.client, &l.reason) })
}

func leftOut(ctx context.Context, q database.Querier, id uuid.UUID) ([]string, error) {
	list, err := leftList(ctx, q, id)
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, l := range list {
		ids = append(ids, l.client)
	}
	who, err := clients.Names(ctx, q, ids)
	out := []string{}
	for _, l := range list {
		out = append(out, who[l.client]+": "+l.reason)
	}
	return out, err
}

// clientsAfter gives the clients of a block by their key.
func (b block) clientsAfter(ctx context.Context, q database.Querier, branches []uuid.UUID, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	if b.product != nil {
		return accounts.WithProduct(ctx, q, *b.product, branches, after, limit)
	}
	return b.some(branches).After(ctx, q, after, limit)
}

func (b block) some(branches []uuid.UUID) clients.Some {
	return clients.Some{Offices: branches, Companies: b.who == coreapi.BlockCompanies, Level: value(b.clientLevel)}
}

// touches counts the clients, without those who are left out.
func (b block) touches(ctx context.Context, q database.Querier, branches, but []uuid.UUID) (n int, err error) {
	if b.product != nil {
		n, err = accounts.CountWithProduct(ctx, q, *b.product, branches)
		if err != nil {
			return 0, err
		}
		for _, id := range but {
			if has, err := accounts.Has(ctx, q, id, []uuid.UUID{*b.product}); err != nil {
				return 0, err
			} else if len(has) > 0 {
				n--
			}
		}
		return n, nil
	}
	some := b.some(branches)
	if n, err = some.Count(ctx, q); err != nil || len(but) == 0 {
		return n, err
	}
	some.Among = but
	less, err := some.Count(ctx, q)
	return n - less, err
}

// CheckBlock says whom a block would touch.
func (m *Module) CheckBlock(ctx context.Context, tx pgx.Tx, in coreapi.ClientBlockInput) (out coreapi.ClientBlockChecked, err error) {
	b, _, _, err := m.blockForm(ctx, tx, in)
	if err != nil {
		return out, err
	}
	branches, err := branchesOf(ctx, tx, b.offices)
	if err != nil {
		return out, err
	}
	out.Branches = len(branches)
	but := []uuid.UUID{}
	for _, x := range in.LeftOut {
		but = append(but, x.ClientId)
	}
	if out.Clients, err = b.touches(ctx, tx, branches, but); err != nil {
		return out, err
	}
	if b.level != coreapi.BlockServices {
		who, err := accounts.Instructions(ctx, tx, branches, b.product, "", nil)
		if err != nil {
			return out, err
		}
		some := b.some(branches)
		some.Among = slices.DeleteFunc(slices.Clone(who), func(id uuid.UUID) bool { return slices.Contains(but, id) })
		found := map[uuid.UUID]bool{}
		for after := uuid.Nil; ; {
			page, err := some.After(ctx, tx, after, 1000)
			if err != nil {
				return out, err
			}
			for _, id := range page {
				found[id] = true
			}
			if len(page) < 1000 {
				break
			}
			after = page[len(page)-1]
		}
		for _, id := range who {
			if found[id] {
				out.Standing++
			}
		}
	}
	out.Texts, err = m.allTexts(ctx, tx, b.level, b.texts)
	return out, err
}

func (m *Module) Blocks(ctx context.Context, q database.Querier, p coreapi.ListClientBlocksParams) (out coreapi.ClientBlockList, err error) {
	out.Items = []coreapi.ClientBlock{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices, err := seen(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	a := ask{parts: []string{inState(p.State, "ends_at")}}
	if offices != nil {
		a.and(`offices && ?`, offices)
	}
	if after != nil {
		a.and(`id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := blocks(ctx, q, a.page(limit), a.args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = m.showBlocks(ctx, q, list)
	return out, err
}

func (m *Module) showBlocks(ctx context.Context, q database.Querier, list []block) ([]coreapi.ClientBlock, error) {
	var ids, offices, changes, items []uuid.UUID
	for _, b := range list {
		ids, offices, changes = append(ids, b.id), append(offices, b.offices...), append(changes, b.change)
		if b.changed != nil {
			changes = append(changes, *b.changed)
		}
		if b.product != nil {
			items = append(items, *b.product)
		}
	}
	names, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	who, err := m.Who(ctx, q, changes)
	if err != nil {
		return nil, err
	}
	stopped, err := stoppedBy(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	product, err := products.Names(ctx, q, items)
	if err != nil {
		return nil, err
	}
	rules, err := clients.Rules(ctx, q)
	if err != nil {
		return nil, err
	}
	type counts struct{ left, told int }
	more := map[uuid.UUID]counts{}
	rows, err := q.Query(ctx, `SELECT b.id, (SELECT count(*) FROM limits.left_out o WHERE o.block_id = b.id AND o.until_at IS NULL), coalesce((SELECT t.told FROM limits.telling t WHERE t.record_id = b.id), 0) FROM limits.block b WHERE b.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var k counts
	if _, err := pgx.ForEachRow(rows, []any{&id, &k.left, &k.told}, func() error { more[id] = k; return nil }); err != nil {
		return nil, err
	}
	out := make([]coreapi.ClientBlock, len(list))
	for n, b := range list {
		out[n] = coreapi.ClientBlock{Id: b.id, Version: b.version, Offices: named(names, b.offices), Who: b.who, Level: b.level, Reason: b.reason, Note: b.note, State: b.state, StartsAt: b.starts, EndsAt: b.ends, Urgent: b.urgent,
			PausePenalties: b.pause, EndReason: b.endReason, LeftOut: more[b.id].left, Told: more[b.id].told, Stopped: stopped[b.id], Made: who[b.change]}
		if b.urgent {
			out[n].WantedUntil = b.wanted
		}
		if b.product != nil {
			out[n].Product = &coreapi.Named{Id: *b.product, Name: product[*b.product]}
		}
		if b.clientLevel != nil {
			out[n].ClientLevel = &rules.Levels[*b.clientLevel-1].Name
		}
		if b.changed != nil {
			by := who[*b.changed]
			out[n].Changed = &by
		}
	}
	return out, nil
}

// Block is one block with everything about it.
func (m *Module) Block(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.ClientBlockFull, err error) {
	offices, err := seen(ctx, q, nil)
	if err != nil {
		return out, err
	}
	list, err := blocks(ctx, q, `WHERE id = $1 AND ($2::uuid[] IS NULL OR offices && $2)`, id, offices)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	b := list[0]
	shown, err := m.showBlocks(ctx, q, list)
	if err != nil {
		return out, err
	}
	out.Block = shown[0]
	left, err := leftList(ctx, q, id)
	if err != nil {
		return out, err
	}
	who := []uuid.UUID{}
	for _, l := range left {
		who = append(who, l.client)
	}
	names, err := shorts(ctx, q, who)
	if err != nil {
		return out, err
	}
	out.LeftOut = []coreapi.BlockLeftOutShown{}
	for _, l := range left {
		out.LeftOut = append(out.LeftOut, coreapi.BlockLeftOutShown{Client: names(l.client), Reason: l.reason})
	}
	if out.Texts, err = m.allTexts(ctx, q, b.level, b.texts); err != nil {
		return out, err
	}
	write, err := m.reader(ctx, q, b)
	if err != nil {
		return out, err
	}
	for n := range out.Texts {
		out.Texts[n].Text = write(out.Texts[n].Language)
	}
	branches, err := branchesOf(ctx, q, b.offices)
	if err != nil {
		return out, err
	}
	out.Clients, err = b.touches(ctx, q, branches, who)
	return out, err
}
