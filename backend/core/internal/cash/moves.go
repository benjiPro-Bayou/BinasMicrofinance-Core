package cash

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// move is cash that goes from one place to another.
type move struct {
	ID         uuid.UUID
	Kind       coreapi.CashMoveKind
	Office     uuid.UUID
	From, To   *uuid.UUID // turns
	Account    *uuid.UUID
	Date       day.Date
	Currency   string
	Amount     string
	Notes      *coreapi.CashNotes
	Note, Slip *string
	State      coreapi.CashMoveState
	Reason     *string
	By         uuid.UUID
	EndedBy    *uuid.UUID
	EndedAt    *time.Time
}

const moveColumns = `m.id, m.kind, m.office_id, m.from_turn, m.to_turn, m.account_id, m.business_date, m.currency, m.amount::text, m.notes, m.note, m.slip, m.state, m.reason, m.made_by, m.ended_by, m.ended_at`

func readMoves(ctx context.Context, q database.Querier, where string, args ...any) ([]move, error) {
	rows, err := q.Query(ctx, `SELECT `+moveColumns+` FROM cash.move m WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[move])
}

// from gives the place that the cash leaves.
func (m move) from() place {
	if m.From != nil {
		return place{id: *m.From, office: m.Office, turn: *m.From}
	}
	return vaultOf(m.Office)
}

func (m move) values(ctx context.Context, q database.Querier, a money.Amount) (map[string]any, error) {
	out := map[string]any{"amount": told(a), "way": m.Kind, "state": m.State}
	ids := []uuid.UUID{}
	for _, t := range []*uuid.UUID{m.From, m.To} {
		if t != nil {
			ids = append(ids, *t)
		}
	}
	list, err := turns(ctx, q, `t.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out["name"] = "Vault"
	for _, t := range list {
		if m.From != nil && *m.From == t.ID {
			out["from"], out["name"] = t.Name, t.Name
		} else {
			out["to"] = t.Name
			if m.From == nil {
				out["name"] = t.Name
			}
		}
	}
	if m.Account != nil {
		out["bank"] = *m.Account
	}
	if m.Notes != nil {
		out["notes"] = *m.Notes
	}
	for name, v := range map[string]*string{"note": m.Note, "slip": m.Slip, "reason": m.Reason} {
		if v != nil {
			out[name] = *v
		}
	}
	return out, nil
}

// send keeps a new move. A move that is done at once has the notes that were
// counted.
func (m *move) send(ctx context.Context, tx pgx.Tx, c change.Record, a money.Amount) error {
	m.Note, m.Slip = empty(m.Note), empty(m.Slip)
	if err := record.Texts(map[string]*string{"note": m.Note, "slip": m.Slip}); err != nil {
		return err
	}
	var ended *time.Time
	if m.State == coreapi.CashMoveDone {
		now := time.Now()
		ended = &now
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO cash.move (kind, office_id, from_turn, to_turn, account_id, business_date, currency, amount, notes, note, slip, state, made_by, ended_at, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
		m.Kind, m.Office, m.From, m.To, m.Account, c.BusinessDate, a.Currency().Code(), a.Decimal().String(), m.Notes, m.Note, m.Slip, m.State, c.Actor.ID, ended, c.ID).Scan(&m.ID); err != nil {
		return err
	}
	values, err := m.values(ctx, tx, a)
	if err != nil {
		return err
	}
	return saved(ctx, tx, c, audit.Line{Record: moveRecord, ID: m.ID, Office: m.Office, New: values})
}

// toDrawer holds cash in the vault until the cashier has counted it.
func toDrawer(ctx context.Context, tx pgx.Tx, c change.Record, t turn, a money.Amount, note *string) error {
	v, err := vault(ctx, tx, c, t.Office, a.Currency())
	if err != nil {
		return err
	}
	if err := t.fits(ctx, tx, a); err != nil {
		return err
	}
	if err := v.hold(ctx, tx, a); err != nil {
		return err
	}
	m := move{Kind: coreapi.CashMoveToDrawer, Office: t.Office, To: &t.ID, Note: note, State: coreapi.CashMoveOnTheWay}
	if err := m.send(ctx, tx, c, a); err != nil {
		return err
	}
	return live.Tell(ctx, tx, t.User, "requests")
}

// fits refuses cash that would bring a drawer above its limit, together with
// what is on its way already.
func (t turn) fits(ctx context.Context, tx pgx.Tx, a money.Amount) error {
	most, err := t.limit(a.Currency())
	if err != nil || most == nil {
		return err
	}
	var text string
	if err := tx.QueryRow(ctx, `
		SELECT (coalesce((SELECT amount FROM cash.balance WHERE place_id = $1 AND currency = $2), 0)
			+ coalesce((SELECT sum(amount) FROM cash.move WHERE to_turn = $1 AND currency = $2 AND state = 'on_the_way'), 0))::text`, t.ID, a.Currency().Code()).Scan(&text); err != nil {
		return err
	}
	there, err := parse(text, a.Currency())
	if err != nil {
		return err
	}
	if there.Decimal().Add(a.Decimal()).GreaterThan(most.Decimal()) {
		return httpapi.Wrong("amount", "above_drawer_limit", "at most "+told(*most)+" may lie in this drawer")
	}
	return nil
}

// toVault brings counted cash back. Whoever approved it has taken it.
func toVault(ctx context.Context, tx pgx.Tx, c change.Record, t turn, a money.Amount, notes coreapi.CashNotes, note *string, source string) error {
	v, err := vault(ctx, tx, c, t.Office, a.Currency())
	if err != nil {
		return err
	}
	m := move{Kind: coreapi.CashMoveToVault, Office: t.Office, From: &t.ID, Notes: &notes, Note: note, State: coreapi.CashMoveDone}
	if err := m.send(ctx, tx, c, a); err != nil {
		return err
	}
	return pass(ctx, tx, c, m.ID, t.place(), v, a, coreapi.CashLineVault, source)
}

// pass moves cash between two places of an office, in the drawers and in the
// books. Between two tellers the books stay, because it is one account.
func pass(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, from, to place, a money.Amount, kind coreapi.CashLineKind, source string) error {
	// Always in the order of the key, so that two moves between the same
	// drawers never wait for each other in a circle.
	lines := []struct {
		place
		amount money.Amount
	}{{from, a.Neg()}, {to, a}}
	if to.id.String() < from.id.String() {
		slices.Reverse(lines)
	}
	for _, l := range lines {
		if _, _, err := l.book(ctx, tx, c, line{kind: kind, source: source, sourceID: id, amount: l.amount}); err != nil {
			return err
		}
	}
	debit, err := accountOf(ctx, tx, to)
	if err != nil {
		return err
	}
	credit, err := accountOf(ctx, tx, from)
	if err != nil || debit == credit {
		return err
	}
	return books(ctx, tx, c, from.office, source, id, a, debit, credit)
}

// Ask asks the vault for cash.
func Ask(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CashAsk) error {
	t, a, err := mineWith(ctx, tx, c, in.Currency, in.Amount)
	if err != nil {
		return err
	}
	if err := toDrawer(ctx, tx, c, t, a, in.Note); err != nil {
		return err
	}
	return moves(ctx, tx, c, a)
}

func mineWith(ctx context.Context, tx pgx.Tx, c change.Record, currency, amount string) (turn, money.Amount, error) {
	t, err := mine(ctx, tx, c)
	if err != nil {
		return t, money.Amount{}, err
	}
	if err := start(ctx, tx, c, t.Office); err != nil {
		return t, money.Amount{}, err
	}
	a, err := some(ctx, tx, "", currency, amount)
	return t, a, err
}

// Give sends cash from the vault to an open drawer.
func Give(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, in coreapi.CashGive) error {
	if err := start(ctx, tx, c, office); err != nil {
		return err
	}
	a, err := some(ctx, tx, "", in.Currency, in.Amount)
	if err != nil {
		return err
	}
	t, err := openTurn(ctx, tx, in.TurnId, office, "SHARE")
	if err != nil {
		return err
	}
	if err := toDrawer(ctx, tx, c, t, a, in.Note); err != nil {
		return err
	}
	return moves(ctx, tx, c, a)
}

// Return brings cash of the own drawer back to the vault.
func Return(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CashReturn) error {
	t, err := mine(ctx, tx, c)
	if err != nil {
		return err
	}
	if err := start(ctx, tx, c, t.Office); err != nil {
		return err
	}
	a, err := notesOf(ctx, tx, in.Currency, in.Notes)
	if err != nil {
		return err
	}
	if err := toVault(ctx, tx, c, t, a, in.Notes, in.Note, "cash.move"); err != nil {
		return err
	}
	return moves(ctx, tx, c, a)
}

// notesOf adds up counted notes, and wants at least one.
func notesOf(ctx context.Context, q database.Querier, code string, notes coreapi.CashNotes) (money.Amount, error) {
	k, _, err := currencies(ctx, q)
	if err != nil {
		return money.Amount{}, err
	}
	a, err := k.sum("notes", code, notes)
	if err == nil && !a.IsPositive() {
		err = httpapi.Wrong("notes", "field_missing", "count the notes and coins")
	}
	return a, err
}

// Pass gives cash to another teller of the same office.
func Pass(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CashGive) error {
	t, a, err := mineWith(ctx, tx, c, in.Currency, in.Amount)
	if err != nil {
		return err
	}
	if in.TurnId == t.ID {
		return httpapi.Wrong("turn_id", "own_drawer", "this is your own drawer")
	}
	to, err := openTurn(ctx, tx, in.TurnId, t.Office, "SHARE")
	if err != nil {
		return err
	}
	if err := to.fits(ctx, tx, a); err != nil {
		return err
	}
	if err := t.place().hold(ctx, tx, a); err != nil {
		return err
	}
	m := move{Kind: coreapi.CashMoveToTeller, Office: t.Office, From: &t.ID, To: &to.ID, Note: in.Note, State: coreapi.CashMoveOnTheWay}
	if err := m.send(ctx, tx, c, a); err != nil {
		return err
	}
	if err := live.Tell(ctx, tx, to.User, "requests"); err != nil {
		return err
	}
	return moves(ctx, tx, c, a)
}

// held gives a move that is still on its way, for this change alone, with the
// drawers it belongs to. The order is the one of closing a drawer.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID) (m move, open []turn, a money.Amount, err error) {
	list, err := readMoves(ctx, tx, `m.id = $1`, id)
	if err != nil {
		return m, nil, a, err
	}
	if len(list) == 0 {
		return m, nil, a, record.NotFound
	}
	if open, err = turns(ctx, tx, `t.id = ANY($1) AND t.state = 'open' ORDER BY t.id FOR SHARE OF t`, []*uuid.UUID{list[0].From, list[0].To}); err != nil {
		return m, nil, a, err
	}
	if list, err = readMoves(ctx, tx, `m.id = $1 AND m.state = 'on_the_way' FOR UPDATE`, id); err != nil {
		return m, nil, a, err
	}
	if len(list) == 0 {
		return m, nil, a, errMoveOver
	}
	currency, err := organisation.Currency(ctx, tx, list[0].Currency)
	if err != nil {
		return m, nil, a, err
	}
	a, err = parse(list[0].Amount, currency)
	return list[0], open, a, err
}

func (m *move) end(ctx context.Context, tx pgx.Tx, c change.Record, a money.Amount, state coreapi.CashMoveState, notes *coreapi.CashNotes, reason *string) error {
	old, err := m.values(ctx, tx, a)
	if err != nil {
		return err
	}
	m.State, m.Reason = state, reason
	if notes != nil {
		m.Notes = notes
	}
	if _, err := tx.Exec(ctx, `UPDATE cash.move SET state = $2, notes = $3, reason = $4, ended_by = $5, ended_at = clock_timestamp() WHERE id = $1`, m.ID, state, m.Notes, reason, c.Actor.ID); err != nil {
		return inWords(err)
	}
	now, err := m.values(ctx, tx, a)
	if err != nil {
		return err
	}
	if err := saved(ctx, tx, c, audit.Line{Record: moveRecord, ID: m.ID, Office: m.Office, Old: old, New: now}); err != nil {
		return err
	}
	if m.By == c.Actor.ID {
		return nil
	}
	return live.Tell(ctx, tx, m.By, "requests")
}

// Accept takes cash into the own drawer, after it was counted.
func Accept(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CashAccept) error {
	list, err := readMoves(ctx, tx, `m.id = $1`, id)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		if err := start(ctx, tx, c, list[0].Office); err != nil {
			return err
		}
	}
	m, open, a, err := held(ctx, tx, id)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(open, func(t turn) bool { return m.To != nil && t.ID == *m.To })
	if n < 0 || open[n].User != c.Actor.ID {
		return errNotTaker
	}
	counted, err := notesOf(ctx, tx, m.Currency, in.Notes)
	if err != nil {
		return err
	}
	if same, err := counted.Compare(a); err != nil || same != 0 {
		return errors.Join(err, httpapi.Wrong("notes", "cash_not_same", "you counted "+told(counted)+", and "+told(a)+" was sent; if it is not the same, refuse it"))
	}
	if err := m.from().hold(ctx, tx, a.Neg()); err != nil {
		return err
	}
	kind := coreapi.CashLineVault
	if m.Kind == coreapi.CashMoveToTeller {
		kind = coreapi.CashLineTeller
	}
	if err := pass(ctx, tx, c, m.ID, m.from(), open[n].place(), a, kind, "cash.move"); err != nil {
		return err
	}
	return m.end(ctx, tx, c, a, coreapi.CashMoveDone, &in.Notes, nil)
}

// Refuse stops cash on its way. Whoever gets it can say no, and whoever sent
// it can take it back.
func Refuse(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CashRefuse) error {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return err
	}
	m, open, a, err := held(ctx, tx, id)
	if err != nil {
		return err
	}
	if m.By != c.Actor.ID && !slices.ContainsFunc(open, func(t turn) bool { return t.User == c.Actor.ID }) {
		return errNotTaker
	}
	if err := m.from().hold(ctx, tx, a.Neg()); err != nil {
		return err
	}
	return m.end(ctx, tx, c, a, coreapi.CashMoveRefused, nil, &in.Reason)
}

// stop refuses a move because its drawer is closed by somebody else.
func stop(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, reason string) error {
	m, _, a, err := held(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := m.from().hold(ctx, tx, a.Neg()); err != nil {
		return err
	}
	return m.end(ctx, tx, c, a, coreapi.CashMoveRefused, nil, &reason)
}

// Bank moves cash between the vault and the bank.
func Bank(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, in coreapi.CashBank) error {
	if err := start(ctx, tx, c, office); err != nil {
		return err
	}
	a, err := notesOf(ctx, tx, in.Currency, in.Notes)
	if err != nil {
		return err
	}
	list, err := banks(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(b coreapi.Named) bool { return b.Id == in.AccountId }) {
		return httpapi.Wrong("account_id", "not_found", "choose an account of a bank")
	}
	v, err := vault(ctx, tx, c, office, a.Currency())
	if err != nil {
		return err
	}
	here, err := accountOf(ctx, tx, v)
	if err != nil {
		return err
	}
	m := move{Kind: coreapi.CashMoveFromBank, Office: office, Account: &in.AccountId, Notes: &in.Notes, Note: in.Note, Slip: in.Slip, State: coreapi.CashMoveDone}
	l, debit, credit := a, here, in.AccountId
	if in.Direction == coreapi.CashToBank {
		m.Kind, l, debit, credit = coreapi.CashMoveToBank, a.Neg(), in.AccountId, here
	}
	if err := m.send(ctx, tx, c, a); err != nil {
		return err
	}
	if _, _, err := v.book(ctx, tx, c, line{kind: coreapi.CashLineBank, source: "cash.bank", sourceID: m.ID, reference: m.Slip, amount: l}); err != nil {
		return err
	}
	if err := books(ctx, tx, c, office, "cash.bank", m.ID, a, debit, credit); err != nil {
		return err
	}
	return moves(ctx, tx, c, a)
}

// banks are the accounts of the ledger with the tag Bank.
func banks(ctx context.Context, q database.Querier) ([]coreapi.Named, error) {
	all, err := ledger.Accounts(ctx, q)
	out := []coreapi.Named{}
	for _, a := range all {
		if !a.Header && a.Status == coreapi.LedgerAccountStatusActive && a.Kind == coreapi.Asset && a.Tag != nil && *a.Tag == "Bank" {
			out = append(out, coreapi.Named{Id: a.Id, Name: a.Code + " " + a.Name})
		}
	}
	return out, err
}

// CountVault counts one currency in the vault.
func CountVault(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, in coreapi.CashCountInput) error {
	if err := start(ctx, tx, c, office); err != nil {
		return err
	}
	k, _, err := currencies(ctx, tx)
	if err != nil {
		return err
	}
	currency, err := k.of(in.Currency)
	if err != nil {
		return err
	}
	v, err := vault(ctx, tx, c, office, currency)
	if err != nil {
		return err
	}
	x, err := countOne(ctx, tx, c, k, v, "", in)
	if err != nil {
		return err
	}
	one := counted{[]count{x}}
	if err := saved(ctx, tx, c, audit.Line{Record: VaultRecord, ID: office, Office: office, Old: map[string]any{"name": "Vault", "counted": []string{told(x.expected)}}, New: one.values(map[string]any{"name": "Vault"})}); err != nil {
		return err
	}
	return moves(ctx, tx, c, one.amounts()...)
}

// CloseDay counts the vault and closes the day of an office. After it nothing
// moves there until the next business date.
func CloseDay(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, in coreapi.CashDayClose) error {
	if err := holdDay(ctx, tx, c, office, "UPDATE"); err != nil {
		return err
	}
	open, err := turns(ctx, tx, `t.office_id = $1 AND t.state = 'open' ORDER BY d.name LIMIT 1`, office)
	if err != nil {
		return err
	}
	if len(open) > 0 {
		return errDrawerOpen
	}
	k, _, err := currencies(ctx, tx)
	if err != nil {
		return err
	}
	// Cash that only the books know so far must be counted too.
	for _, code := range slices.Sorted(maps.Keys(k)) {
		currency, err := k.of(code)
		if err != nil {
			return err
		}
		if _, err := vault(ctx, tx, c, office, currency); err != nil {
			return err
		}
	}
	x, err := settle(ctx, tx, c, k, vaultOf(office), in.Counts)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE cash.vault SET closed_day = $2, closed_at = clock_timestamp(), closed_by = $3 WHERE office_id = $1`, office, c.BusinessDate, c.Actor.ID); err != nil {
		return err
	}
	if err := saved(ctx, tx, c, audit.Line{Record: VaultRecord, ID: office, Office: office, New: x.values(map[string]any{"name": "Vault", "day_closed": c.BusinessDate})}); err != nil {
		return err
	}
	return moves(ctx, tx, c, x.amounts()...)
}
