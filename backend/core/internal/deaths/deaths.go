// Package deaths keeps what is still to do after a client died: who pays the
// loans, what the insurer says, and who gets the money on the accounts.
package deaths

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Record is the name of a death in the audit trail.
const Record = "deaths.case"

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "organisation.office.view", "accounts.account.view", "loans.account.view"}
	more := append(see, "deaths.case.view")
	return []action.Definition{
		{Name: "deaths.case.view", Kind: action.View, Text: "See clients who died and what is still to do", Needs: see},
		{Name: "deaths.case.record", Kind: action.Change, Text: "Write down the death of a client, take it back, and close the client", Needs: more},
		{Name: "deaths.loan.decide", Kind: action.Change, Text: "Say who pays the loans of a client who died", Needs: more},
		{Name: "deaths.claim.answer", Kind: action.Money, Text: "Write down what an insurer paid for a client who died", Needs: more},
		{Name: "deaths.family.pay", Kind: action.Money, Text: "Give the money of a client who died to the family, or pay a loan with it", Needs: more},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errOver  = problem("death_over", "this case is finished or was taken back")
	errWent  = problem("death_went_on", "an insurer paid or the family got money already, so this death is not taken back any more")
	errClaim = problem("claim_not_asked", "the insurer was not asked for this loan")
)

type Module struct {
	Clients  *clients.Module
	Accounts *accounts.Module
	Loans    *loans.Module
}

// Join lets the case go along with its client.
func Join(c *clients.Module) {
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, _ change.Record, client uuid.UUID, w clients.Way) error {
		_, err := tx.Exec(ctx, `UPDATE deaths.death SET office_id = $2 WHERE client_id = $1`, client, w.To)
		return err
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE deaths.death SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}

// death is a case with everything that the database keeps.
type death struct {
	coreapi.Death
	client, office uuid.UUID
	told, family   string
	relation, note *string
	reason         *string
	files          []uuid.UUID
	written        day.Date // the business date
	went           bool
	version        int
	loans          []claim
}

// claim is what is known about one loan.
type claim struct {
	loan     uuid.UUID
	payer    *coreapi.DeathPayer
	state    *coreapi.DeathClaimState
	asked    *day.Date
	answered *day.Date
	paid     *decimal.Decimal
	movement *uuid.UUID
	note     *string
}

func (d *death) of(loan uuid.UUID) (*claim, error) {
	for n := range d.loans {
		if d.loans[n].loan == loan {
			return &d.loans[n], nil
		}
	}
	return nil, record.NotFound
}

// held reads a case that somebody wants to change.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*death, error) {
	list, err := read(ctx, tx, `WHERE d.id = $1 FOR UPDATE OF d`, id)
	switch {
	case err != nil:
		return nil, err
	case len(list) == 0:
		return nil, record.NotFound
	}
	d := &list[0]
	if err := reach.Check(ctx, d.office); err != nil {
		return nil, err
	}
	if d.State != coreapi.DeathOpen {
		return nil, errOver
	}
	if d.version != version {
		return nil, record.Changed
	}
	d.loans, err = claims(ctx, tx, id)
	return d, err
}

// saves writes a case with a line of what was done.
func (d *death) saves(ctx context.Context, tx pgx.Tx, c change.Record, what map[string]any) (int, error) {
	values := map[string]any{}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: d.Id, Office: d.office}, d.version, map[string]error{"death_pkey": record.Changed, "death_client": problem("death_there", "this death is written down already")}, func() (*map[string]any, error) {
		list, err := read(ctx, tx, `WHERE d.id = $1`, d.Id)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		x := list[0]
		values = map[string]any{"name": x.Client.Name, "died on": x.DiedOn, "told by": x.told, "family": x.family, "state": x.State, "files": x.files}
		for name, text := range map[string]*string{"relation": x.relation, "note": x.note, "reason": x.reason} {
			if text != nil {
				values[name] = *text
			}
		}
		if x.version > d.version { // after it was written
			for name, v := range what {
				values[name] = v
			}
		}
		return &values, nil
	}, func() error {
		return record.Write(ctx, tx, d.version, `
			INSERT INTO deaths.death (id, client_id, office_id, files, state, reason, went, change_id, died_on, told_by, family, relation, note, written_on, version) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::integer + 1)`, `
			UPDATE deaths.death SET client_id = $2, office_id = $3, files = $4, state = $5, reason = $6, went = $7, change_id = $8, version = version + 1
			WHERE id = $1 AND died_on = $9 AND told_by = $10 AND family = $11 AND relation IS NOT DISTINCT FROM $12 AND note IS NOT DISTINCT FROM $13 AND written_on = $14 AND version = $15`,
			d.Id, d.client, d.office, d.files, d.State, d.reason, d.went, c.ID, d.DiedOn, d.told, d.family, d.relation, d.note, d.written)
	})
}

// attach adds papers to the case.
func (d *death) attach(ctx context.Context, tx pgx.Tx, c change.Record, list []uuid.UUID) error {
	d.files = append(d.files, list...)
	return files.Attach(ctx, tx, c, "files", Record, d.Id, list)
}

func (x *claim) write(ctx context.Context, tx pgx.Tx, death uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO deaths.loan (death_id, loan_id, payer, claim, asked_on, answered_on, paid, movement_id, note) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (death_id, loan_id) DO UPDATE SET payer = excluded.payer, claim = excluded.claim, asked_on = excluded.asked_on, answered_on = excluded.answered_on, paid = excluded.paid, movement_id = excluded.movement_id, note = excluded.note`,
		death, x.loan, x.payer, x.state, x.asked, x.answered, x.paid, x.movement, x.note)
	return err
}

// pays says who pays a loan from now on. An insurer is asked on this day,
// unless it paid something already.
func (x *claim) pays(who *coreapi.DeathPayer, today day.Date) {
	x.payer = who
	if who == nil || *who != coreapi.PayerInsurer || x.state != nil && *x.state != coreapi.ClaimRefused {
		return
	}
	asked := coreapi.ClaimAsked
	x.state, x.asked, x.answered = &asked, &today, nil
}

func trim(text *string) *string {
	if text != nil && *text == "" {
		return nil
	}
	return text
}

// Write writes down that a client died. The loans and the accounts stop.
func (m *Module) Write(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.DeathInput) (int, error) {
	in.Relation, in.Note = trim(in.Relation), trim(in.Note)
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	if err := record.Texts(map[string]*string{"told_by": &in.ToldBy, "family": &in.Family, "relation": in.Relation, "note": in.Note}); err != nil {
		return 0, err
	}
	all, err := clients.Shorts(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	who, there := all[in.ClientId]
	if !there {
		return 0, httpapi.Wrong("client_id", "client_unknown", "this client does not exist")
	}
	if err := reach.Check(ctx, who.Office); err != nil {
		return 0, err
	}
	d := &death{Death: coreapi.Death{Id: id, DiedOn: in.DiedOn, State: coreapi.DeathOpen}, client: in.ClientId, office: who.Office, told: in.ToldBy, family: in.Family, relation: in.Relation, note: in.Note, written: c.BusinessDate}
	if err := d.attach(ctx, tx, c, in.Files); err != nil {
		return 0, err
	}
	version, err := d.saves(ctx, tx, c, map[string]any{"number of the client": who.Number})
	if err != nil {
		return version, err
	}
	if _, err := m.Clients.Died(ctx, tx, k, c, in.ClientId, in.DiedOn); err != nil {
		return version, err
	}
	stopped, err := m.Loans.Died(ctx, tx, c, in.ClientId, in.DiedOn)
	if err != nil {
		return version, err
	}
	for _, l := range stopped {
		x := claim{loan: l}
		x.pays(in.Payer, c.BusinessDate)
		if err := x.write(ctx, tx, id); err != nil {
			return version, err
		}
	}
	return version, m.Accounts.Died(ctx, tx, c, in.ClientId, id, in.DiedOn)
}

// Withdraw takes a death back that was a mistake.
func (m *Module) Withdraw(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.DeathWithdrawal) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if d.gone() {
		return 0, errWent
	}
	d.State, d.reason = coreapi.DeathWithdrawn, &in.Reason
	version, err := d.saves(ctx, tx, c, nil)
	if err != nil {
		return version, err
	}
	if err := m.Clients.Lives(ctx, tx, k, c, d.client); err != nil {
		return version, err
	}
	if err := m.Loans.Lives(ctx, tx, c, d.client); err != nil {
		return version, err
	}
	return version, m.Accounts.Lives(ctx, tx, c, d.client, id, d.written)
}

// gone says that money went or came because of the death.
func (d *death) gone() bool {
	for _, x := range d.loans {
		if x.movement != nil {
			return true
		}
	}
	return d.went
}

// numberOf gives the number of a loan for the audit trail.
func numberOf(ctx context.Context, q database.Querier, loan uuid.UUID) (string, error) {
	all, err := loans.Numbers(ctx, q, []uuid.UUID{loan})
	return all[loan], err
}

// Decide says who pays one of the loans.
func (m *Module) Decide(ctx context.Context, tx pgx.Tx, c change.Record, id, loan uuid.UUID, in coreapi.DeathPayerInput) (int, error) {
	if !in.Payer.Valid() {
		return 0, httpapi.Wrong("payer", "not_in_list", "this is not one of the choices")
	}
	in.Note = trim(in.Note)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	x, err := d.of(loan)
	if err != nil {
		return 0, err
	}
	if s, err := loans.StoppedLoans(ctx, tx, []uuid.UUID{loan}); err != nil {
		return 0, err
	} else if !s[loan].Runs {
		return 0, problem("loan_over", "this loan is not running any more")
	}
	number, err := numberOf(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	version, err := d.saves(ctx, tx, c, map[string]any{"loan": number, "paid by": in.Payer})
	if err != nil {
		return version, err
	}
	x.pays(&in.Payer, c.BusinessDate)
	if in.Note != nil {
		x.note = in.Note
	}
	return version, x.write(ctx, tx, id)
}

// Answer writes down what the insurer said. Another answer takes the place of
// the one before.
func (m *Module) Answer(ctx context.Context, tx pgx.Tx, c change.Record, id, loan uuid.UUID, in coreapi.DeathClaimInput) (int, error) {
	in.Note, in.Paid = trim(in.Note), trim(in.Paid)
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return 0, err
	}
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	x, err := d.of(loan)
	if err != nil {
		return 0, err
	}
	if x.state == nil {
		return 0, errClaim
	}
	if err := d.attach(ctx, tx, c, in.Files); err != nil {
		return 0, err
	}
	number, err := numberOf(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	what := map[string]any{"loan": number, "the insurer pays": "nothing"}
	if in.Paid != nil {
		what["the insurer pays"] = *in.Paid
	}
	version, err := d.saves(ctx, tx, c, what)
	if err != nil {
		return version, err
	}
	note := "Paid by the insurer"
	if in.Note != nil {
		note = *in.Note
	}
	move, amount, err := m.Loans.Insured(ctx, tx, c, loan, x.movement, in.Paid, note)
	if err != nil {
		return version, err
	}
	state := coreapi.ClaimRefused
	if x.movement, x.paid, x.answered, x.note = move, nil, &c.BusinessDate, in.Note; move != nil {
		state, x.paid = coreapi.ClaimPaid, &amount
	} else if x.payer != nil && *x.payer == coreapi.PayerInsurer {
		x.payer = nil // somebody else must pay
	}
	x.state = &state
	return version, x.write(ctx, tx, id)
}

// PayLoan pays a loan with the savings of the client.
func (m *Module) PayLoan(ctx context.Context, tx pgx.Tx, c change.Record, id, loan uuid.UUID, in coreapi.DeathSavingsInput) (int, error) {
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if _, err := d.of(loan); err != nil {
		return 0, err
	}
	alone, number, err := accounts.OnlyOf(ctx, tx, in.AccountId, d.client)
	if err != nil {
		return 0, err
	}
	if !alone {
		return 0, httpapi.Wrong("account_id", "savings_wrong", "choose a savings account that only this client owned")
	}
	of, err := numberOf(ctx, tx, loan)
	if err != nil {
		return 0, err
	}
	version, err := d.saves(ctx, tx, c, map[string]any{"loan": of, "paid from": number, "amount": in.Amount})
	if err != nil {
		return version, err
	}
	_, err = m.Loans.FromEstate(ctx, tx, c, loan, in.AccountId, in.Amount)
	return version, err
}

// PayFamily gives an account with everything on it to the family.
func (m *Module) PayFamily(ctx context.Context, tx pgx.Tx, c change.Record, id, account uuid.UUID, in coreapi.DeathFamilyInput) (int, error) {
	d, note, err := m.paper(ctx, tx, c, id, in.Version, in.Files, in.Note)
	if err != nil {
		return 0, err
	}
	if left, err := m.runs(ctx, tx, d); err != nil {
		return 0, err
	} else if left != "" {
		return 0, problem("death_loan_first", "the loan "+left+" is not paid; pay it first, wait for the insurer, or say that a guarantor or the family pays")
	}
	both, err := accounts.Briefs(ctx, tx, []uuid.UUID{account, in.ToId})
	if err != nil {
		return 0, err
	}
	d.went = true
	version, err := d.saves(ctx, tx, c, map[string]any{"account": both[account].Number, "the family gets it on": both[in.ToId].Number})
	if err != nil {
		return version, err
	}
	return version, m.Accounts.Inherit(ctx, tx, c, d.client, id, account, in.ToId, note)
}

// runs names a loan for which nobody was named who pays, or that can still
// need the savings.
func (m *Module) runs(ctx context.Context, q database.Querier, d *death) (string, error) {
	var ids []uuid.UUID
	for _, x := range d.loans {
		asked := x.state != nil && *x.state == coreapi.ClaimAsked
		if x.payer == nil || *x.payer == coreapi.PayerSavings || *x.payer == coreapi.PayerInsurer && asked {
			ids = append(ids, x.loan)
		}
	}
	all, err := loans.StoppedLoans(ctx, q, ids)
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		if all[id].Runs {
			return numberOf(ctx, q, id)
		}
	}
	return "", nil
}

func (m *Module) paper(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, version int, list []uuid.UUID, note *string) (*death, string, error) {
	note = trim(note)
	if err := record.Texts(map[string]*string{"note": note}); err != nil {
		return nil, "", err
	}
	d, err := held(ctx, tx, id, version)
	if err != nil {
		return nil, "", err
	}
	text := "The owner died"
	if note != nil {
		text = *note
	}
	return d, text, d.attach(ctx, tx, c, list)
}

// Keep lets another owner go on with an account.
func (m *Module) Keep(ctx context.Context, tx pgx.Tx, c change.Record, id, account uuid.UUID, in coreapi.DeathOwnerInput) (int, error) {
	d, _, err := m.paper(ctx, tx, c, id, in.Version, in.Files, in.Note)
	if err != nil {
		return 0, err
	}
	known, err := accounts.Briefs(ctx, tx, []uuid.UUID{account})
	if err != nil {
		return 0, err
	}
	names, err := clients.Names(ctx, tx, []uuid.UUID{in.ClientId})
	if err != nil {
		return 0, err
	}
	d.went = true
	what := map[string]any{"account": known[account].Number, "the account goes on with": names[in.ClientId]}
	if in.Note != nil {
		what["agreed"] = *in.Note
	}
	version, err := d.saves(ctx, tx, c, what)
	if err != nil {
		return version, err
	}
	return version, m.Accounts.GoesOn(ctx, tx, c, d.client, id, account, in.ClientId)
}

// End closes the client when nothing is left.
func (m *Module) End(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.DeathEnd) (int, error) {
	d, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	d.State = coreapi.DeathFinished
	version, err := d.saves(ctx, tx, c, nil)
	if err != nil {
		return version, err
	}
	return version, m.Clients.Buried(ctx, tx, k, c, d.client)
}
