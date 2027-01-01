// Package loans keeps applications for loans: who asks for how much, what
// speaks against it, who said yes, and what the client answered to the facts
// sheet. An application that is ready is the only way to a loan account.
package loans

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls an application, and its files belong
// to it.
const Record = "loans.application"

func Actions() []action.Definition {
	see := []action.Name{"clients.client.view", "groups.group.view"}
	see2 := append(slices.Clone(see), "loans.application.view")
	return []action.Definition{
		{Name: Vouches, Kind: action.Guest, Text: "A guarantor says yes or no in the app"},
		{Name: "loans.application.view", Kind: action.View, Text: "See applications for loans", Needs: see},
		{Name: "loans.application.save", Kind: action.Change, Text: "Make and change an application for a loan", Needs: append(slices.Clone(see), "products.calculator.use", "collateral.item.view", "organisation.employee.view")},
		{Name: "loans.application.end", Kind: action.Change, Text: "Reject or withdraw an application for a loan", Needs: see},
		{Name: "loans.stage.change", Kind: action.Change, Text: "Put an application for a loan into another stage or give it to somebody else", Needs: append(slices.Clone(see2), "organisation.employee.view")},
		{Name: "loans.decision.approve", Kind: action.Money, Text: "Approve a loan", Needs: see2},
		{Name: "loans.committee.approve", Kind: action.Money, Text: "Approve a loan in the credit committee", Needs: see2, People: 2, Votes: true},
		{Name: "loans.answer.record", Kind: action.Change, Text: "Record what the client said to the facts sheet of a loan", Needs: see2},
		{Name: "loans.account.view", Kind: action.View, Text: "See loans", Needs: append(slices.Clone(see), "organisation.currency.view")},
		{Name: "loans.payout.make", Kind: action.Money, Text: "Pay a loan out", Needs: append(slices.Clone(see2), "loans.account.view")},
		{Name: "loans.payout.cancel", Kind: action.Money, Text: "Take a loan back in the first days", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.payment.make", Kind: action.Money, Text: "Pay a loan from a savings account", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.payment.relieve", Kind: action.Money, Text: "Pay a loan as goodwill, or let go of interest, fees and penalties", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.payment.charge", Kind: action.Money, Text: "Add a fee or a penalty to a loan by hand", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.payment.refund", Kind: action.Money, Text: "Give money back that was too much for a loan", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.payment.undo", Kind: action.Money, Text: "Take a payment of a loan back", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.account.paying", Kind: action.Change, Text: "Say from which account a loan is paid", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.change.make", Kind: action.Money, Text: "Give a running loan new terms", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.loss.make", Kind: action.Money, Text: "Charge a loan off, write it off or sell it", Needs: append(slices.Clone(see), "loans.account.view")},
		{Name: "loans.connection.view", Kind: action.View, Text: "See which clients count as one borrower", Needs: see},
		{Name: "loans.connection.save", Kind: action.Change, Text: "Say which clients count as one borrower, and who is a director", Needs: see},
		{Name: "loans.rule.view", Kind: action.View, Text: "See the lending limits"},
		{Name: "loans.rule.save", Kind: action.Change, Text: "Change the lending limits and the debt that a client can have"},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errStage   = problem("loan_stage_wrong", "this cannot be done in the stage of this application")
	errDecided = problem("loan_decided", "this application is decided; take back the yes first")
)

// part is one loan: of the client alone or of one member of a group.
type part struct {
	client                   uuid.UUID
	asked                    decimal.Decimal
	approved                 *decimal.Decimal
	purpose                  *string
	income, expenses, others *decimal.Decimal
	insider                  bool
	monthly                  decimal.Decimal
	contract                 *calculation.Contract
	from                     *products.LoanFrom
	answer                   *coreapi.YesOrNo
	answeredOn               *day.Date
	language                 *string
	readOut                  *bool
	facts                    *coreapi.LoanFacts
	files                    []uuid.UUID
	// The yes of the client to ask the credit bureau, and what it answered.
	bureauAgreed, bureauAsked *day.Date
	bureauSays                *string
}

func (p part) amount() decimal.Decimal {
	if p.approved != nil {
		return *p.approved
	}
	return p.asked
}

// takes says whether this part is still wanted.
func (p part) takes() bool { return p.answer == nil || *p.answer == coreapi.SaidYes }

type guarantor struct {
	client       uuid.UUID
	amount       decimal.Decimal
	relationship string
	answer       coreapi.LoanGuarantorAnswer
}

type security struct {
	item, client uuid.UUID
	name         string
	amount       decimal.Decimal
}

type application struct {
	id                             uuid.UUID
	number                         int64
	client, office, officer, owner uuid.UUID
	product                        uuid.UUID
	currency                       string
	count                          *int
	rate                           *decimal.Decimal
	payoutOn                       day.Date
	firstOn                        *day.Date
	sector, employer, note         *string
	files, replaces                []uuid.UUID
	stage                          coreapi.LoanStage
	stageOn, askedOn               day.Date
	approvedOn, offerUntil         *day.Date
	committee                      bool
	condition, reason              *string
	version                        int
	parts                          []part
	guarantors                     []guarantor
	security                       []security
}

// open are the stages in which something is still to do.
var open = []coreapi.LoanStage{coreapi.StageContact, coreapi.StageDocuments, coreapi.StageChecks, coreapi.StageOffer, coreapi.StageReady}

func (a application) isOpen() bool { return slices.Contains(open, a.stage) }

// decided says whether somebody said yes and that still counts.
func (a application) decided() bool {
	return a.stage == coreapi.StageOffer || a.stage == coreapi.StageReady
}

func (a application) total() (sum decimal.Decimal) {
	for _, p := range a.parts {
		if p.takes() {
			sum = sum.Add(p.amount())
		}
	}
	return sum
}

const columns = `a.id, a.number, a.client_id, a.office_id, a.officer_id, a.owner_id, a.product_id, a.currency, a.installments, a.rate, a.payout_on, a.first_on, a.sector, a.employer, a.note, a.files,
	a.stage, a.stage_on, a.asked_on, a.approved_on, a.offer_until, a.committee, a.condition, a.reason, a.version, a.replaces`

// read gives applications without what is inside of them.
func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]application, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM loans.application a `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a application, err error) {
		return a, r.Scan(&a.id, &a.number, &a.client, &a.office, &a.officer, &a.owner, &a.product, &a.currency, &a.count, &a.rate, &a.payoutOn, &a.firstOn, &a.sector, &a.employer, &a.note, &a.files,
			&a.stage, &a.stageOn, &a.askedOn, &a.approvedOn, &a.offerUntil, &a.committee, &a.condition, &a.reason, &a.version, &a.replaces)
	})
}

// load gives one application with everything, or nothing.
func load(ctx context.Context, q database.Querier, id uuid.UUID) (*application, error) {
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	a := &list[0]
	rows, err := q.Query(ctx, `SELECT client_id, asked, approved, purpose, income, expenses, other_loans, insider, monthly, contract, terms_from, answer, answered_on, language, read_out, facts, files, bureau_agreed_on, bureau_asked_on, bureau_says
		FROM loans.part WHERE application_id = $1 ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	if a.parts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (p part, err error) {
		var contract, from, facts []byte
		if err = r.Scan(&p.client, &p.asked, &p.approved, &p.purpose, &p.income, &p.expenses, &p.others, &p.insider, &p.monthly, &contract, &from, &p.answer, &p.answeredOn, &p.language, &p.readOut, &facts, &p.files, &p.bureauAgreed, &p.bureauAsked, &p.bureauSays); err != nil {
			return p, err
		}
		if contract != nil {
			if err = json.Unmarshal(contract, &p.contract); err == nil {
				err = json.Unmarshal(from, &p.from)
			}
		}
		if err == nil && facts != nil {
			err = json.Unmarshal(facts, &p.facts)
		}
		return p, err
	}); err != nil {
		return nil, err
	}
	if rows, err = q.Query(ctx, `SELECT client_id, amount, relationship, answer FROM loans.guarantor WHERE application_id = $1 ORDER BY position`, id); err != nil {
		return nil, err
	}
	if a.guarantors, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (g guarantor, err error) {
		return g, r.Scan(&g.client, &g.amount, &g.relationship, &g.answer)
	}); err != nil {
		return nil, err
	}
	if rows, err = q.Query(ctx, `SELECT item_id, client_id, name, amount FROM loans.security WHERE application_id = $1 ORDER BY position`, id); err != nil {
		return nil, err
	}
	a.security, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (s security, err error) {
		return s, r.Scan(&s.item, &s.client, &s.name, &s.amount)
	})
	return a, err
}

// lock keeps two decisions apart, so that they cannot use the same limit or
// the same security twice.
func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310051)`)
	return err
}

// stageNames are the stages as the pages call them.
var stageNames = map[coreapi.LoanStage]string{coreapi.StageContact: "First talk", coreapi.StageDocuments: "Papers", coreapi.StageChecks: "Checks and decision", coreapi.StageOffer: "Client reads the facts",
	coreapi.StageReady: "Ready to pay out", coreapi.StageRejected: "Rejected", coreapi.StageWithdrawn: "Withdrawn", coreapi.StagePaid: "Paid out"}

// kept is an application as the second person and the audit trail read it.
func (a application) kept(name string, places int32, trial bool) map[string]any {
	money := func(d decimal.Decimal) string { return a.currency + " " + d.StringFixed(places) }
	out := map[string]any{"name": name, "client": a.client, "office": a.office, "officer": a.officer, "works on it": a.owner, "product": a.product, "stage": stageNames[a.stage], "paid out on": a.payoutOn, "asked on": a.askedOn, "total": money(a.total())}
	if !trial {
		out["number"] = a.number
	}
	put := func(name string, v any, there bool) {
		if there {
			out[name] = v
		}
	}
	put("installments", a.count, a.count != nil)
	put("interest rate", a.rate, a.rate != nil)
	put("first payment on", a.firstOn, a.firstOn != nil)
	put("business sector", a.sector, a.sector != nil)
	put("employer", a.employer, a.employer != nil)
	put("note", a.note, a.note != nil)
	put("condition", a.condition, a.condition != nil)
	put("reason", a.reason, a.reason != nil)
	put("approved on", a.approvedOn, a.approvedOn != nil)
	put("client can accept until", a.offerUntil, a.offerUntil != nil)
	put("decided by the credit committee", true, a.committee)
	put("pays back", a.replaces, len(a.replaces) > 0)
	put("files", a.files, len(a.files) > 0)
	var members, monthly, answers, guarantors, securities []string
	for _, p := range a.parts {
		who := p.client.String() + ": "
		line := who + money(p.asked)
		if p.approved != nil && !p.approved.Equal(p.asked) {
			line += ", approved " + money(*p.approved)
		}
		if p.purpose != nil {
			line += ", " + *p.purpose
		}
		members = append(members, line)
		var means []string
		for _, x := range []struct {
			name string
			v    *decimal.Decimal
		}{{"income", p.income}, {"expenses", p.expenses}, {"loans at others", p.others}, {"this loan", &p.monthly}} {
			if x.v != nil {
				means = append(means, x.name+" "+money(*x.v))
			}
		}
		if p.bureauAgreed != nil {
			means = append(means, "credit bureau allowed on "+p.bureauAgreed.String())
		}
		if p.bureauSays != nil {
			means = append(means, "it answered on "+p.bureauAsked.String()+": "+*p.bureauSays)
		}
		monthly = append(monthly, who+strings.Join(means, ", "))
		if p.answer != nil {
			line := who + string(*p.answer) + ", on " + p.answeredOn.String() + ", in " + *p.language
			if *p.readOut {
				line += ", read out"
			}
			answers = append(answers, line)
			put("signed sheets", p.files, len(p.files) > 0)
		}
	}
	for _, g := range a.guarantors {
		guarantors = append(guarantors, fmt.Sprintf("%s: %s, %s, %s", g.client, money(g.amount), g.relationship, map[coreapi.LoanGuarantorAnswer]string{coreapi.GuarantorWaits: "not asked or no answer yet", coreapi.GuarantorYes: "said yes", coreapi.GuarantorNo: "said no"}[g.answer]))
	}
	for _, s := range a.security {
		securities = append(securities, fmt.Sprintf("%s of %s: %s", s.name, s.client, money(s.amount)))
	}
	out["loans"], out["in a month"] = members, monthly
	put("answers of the client", answers, len(answers) > 0)
	put("guarantors", guarantors, len(guarantors) > 0)
	put("security", securities, len(securities) > 0)
	return out
}

// save writes an application with everything in it, and one line in the audit
// trail. A new stage or somebody else who works on it is one more step.
func (a application) save(ctx context.Context, tx pgx.Tx, r change.Record, before *application, reason *string) (int, error) {
	currency, err := organisation.Currency(ctx, tx, a.currency)
	if err != nil {
		return 0, err
	}
	names, err := clients.Names(ctx, tx, []uuid.UUID{a.client})
	if err != nil {
		return 0, err
	}
	version, places := 0, int32(currency.Decimals())
	if before != nil {
		version = before.version
	}
	return record.Save(ctx, tx, r, audit.Line{Record: Record, ID: a.id, Office: a.office}, version, map[string]error{"application_pkey": record.Changed}, func() (*map[string]any, error) {
		x, err := load(ctx, tx, a.id)
		if err != nil || x == nil {
			return nil, err
		}
		values := x.kept(names[a.client], places, r.Trial())
		return &values, nil
	}, func() error {
		if err := record.Write(ctx, tx, version, `
			INSERT INTO loans.application (id, client_id, office_id, officer_id, owner_id, product_id, currency, installments, rate, payout_on, first_on, sector, employer, note, files, stage, stage_on,
				approved_on, offer_until, committee, condition, reason, change_id, asked_on, replaces, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26::integer + 1)`, `
			UPDATE loans.application SET client_id = $2, office_id = $3, officer_id = $4, owner_id = $5, product_id = $6, currency = $7, installments = $8, rate = $9, payout_on = $10, first_on = $11, sector = $12,
				employer = $13, note = $14, files = $15, stage = $16, stage_on = $17, approved_on = $18, offer_until = $19, committee = $20, condition = $21, reason = $22, change_id = $23, replaces = $25, version = version + 1
			WHERE id = $1 AND asked_on = $24 AND version = $26`,
			a.id, a.client, a.office, a.officer, a.owner, a.product, a.currency, a.count, a.rate, a.payoutOn, a.firstOn, a.sector, a.employer, a.note, a.files, a.stage, a.stageOn,
			a.approvedOn, a.offerUntil, a.committee, a.condition, a.reason, r.ID, a.askedOn, append([]uuid.UUID{}, a.replaces...)); err != nil {
			return err
		}
		if err := a.inside(ctx, tx); err != nil {
			return err
		}
		if before != nil && before.stage == a.stage && before.owner == a.owner && before.approvedOn == a.approvedOn {
			return nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO loans.step (application_id, stage, owner_id, on_day, user_id, reason, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`, a.id, a.stage, a.owner, r.BusinessDate, r.Actor.ID, reason, r.ID)
		return err
	})
}

// inside writes the parts, guarantors and securities anew.
func (a application) inside(ctx context.Context, tx pgx.Tx) error {
	b := &pgx.Batch{}
	for _, table := range []string{"part", "guarantor", "security"} {
		b.Queue(`DELETE FROM loans.`+table+` WHERE application_id = $1`, a.id)
	}
	for n, p := range a.parts {
		if p.approved == nil {
			p.contract, p.from = nil, nil // worked out anew each time until somebody says yes
		}
		files := p.files
		if files == nil {
			files = []uuid.UUID{}
		}
		b.Queue(`INSERT INTO loans.part (application_id, position, client_id, asked, approved, purpose, income, expenses, other_loans, insider, monthly, contract, terms_from, answer, answered_on, language, read_out, facts, files, bureau_agreed_on, bureau_asked_on, bureau_says)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`,
			a.id, n, p.client, p.asked, p.approved, p.purpose, p.income, p.expenses, p.others, p.insider, p.monthly, p.contract, p.from, p.answer, p.answeredOn, p.language, p.readOut, p.facts, files, p.bureauAgreed, p.bureauAsked, p.bureauSays)
	}
	for n, g := range a.guarantors {
		b.Queue(`INSERT INTO loans.guarantor (application_id, position, client_id, amount, relationship, answer) VALUES ($1, $2, $3, $4, $5, $6)`, a.id, n, g.client, g.amount, g.relationship, g.answer)
	}
	for n, s := range a.security {
		b.Queue(`INSERT INTO loans.security (application_id, position, item_id, client_id, name, amount) VALUES ($1, $2, $3, $4, $5, $6)`, a.id, n, s.item, s.client, s.name, s.amount)
	}
	return tx.SendBatch(ctx, b).Close()
}

// Join lets the applications go along with what happens to a client.
func Join(c *clients.Module, g *groups.Module) {
	mine := func(ctx context.Context, q database.Querier, client uuid.UUID) (numbers []int64, err error) {
		rows, err := q.Query(ctx, `
			SELECT number FROM loans.application a WHERE stage = ANY($2) AND (client_id = $1 OR EXISTS (SELECT FROM loans.part p WHERE p.application_id = a.id AND p.client_id = $1 AND p.answer IS DISTINCT FROM 'no')
				OR EXISTS (SELECT FROM loans.guarantor g WHERE g.application_id = a.id AND g.client_id = $1 AND g.answer <> 'no') OR EXISTS (SELECT FROM loans.security s WHERE s.application_id = a.id AND s.client_id = $1))
			ORDER BY number`, client, open)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[int64])
	}
	c.Holds = append(c.Holds, func(ctx context.Context, q database.Querier, client uuid.UUID) (out []string, err error) {
		numbers, err := mine(ctx, q, client)
		for _, n := range numbers {
			out = append(out, fmt.Sprintf("the client is in the loan application %d", n))
		}
		return out, err
	})
	c.Assigned = append(c.Assigned, assigned)
	// What was asked for goes to the new office. Who worked on it there stays
	// until the new office gives it to somebody.
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, w clients.Way) error {
		list, err := read(ctx, tx, `WHERE a.client_id = $1 AND a.stage = ANY($2) ORDER BY a.id FOR UPDATE`, client, open)
		for _, one := range list {
			before, err := load(ctx, tx, one.id)
			if err != nil {
				return err
			}
			now := *before
			if now.office = w.To; w.Staff != nil {
				now.officer, now.owner = *w.Staff, *w.Staff
			}
			if _, err := now.save(ctx, tx, r, before, &w.Reason); err != nil {
				return err
			}
		}
		return err
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, r change.Record, from, to uuid.UUID) error {
		var both bool
		if err := tx.QueryRow(ctx, `
			WITH x AS (SELECT application_id, client_id, 'borrower' AS what FROM loans.part WHERE client_id IN ($1, $2) UNION ALL SELECT application_id, client_id, 'guarantor' FROM loans.guarantor WHERE client_id IN ($1, $2))
			SELECT EXISTS (SELECT FROM x a JOIN x b USING (application_id) JOIN loans.application o ON o.id = application_id WHERE a.client_id = $1 AND b.client_id = $2 AND o.stage = ANY($3))`, from, to, append(slices.Clone(open), coreapi.StagePaid)).Scan(&both); err != nil {
			return err
		}
		if both {
			return problem("both_in_one_loan", "both records are in the same loan application; end or change it first")
		}
		for _, sql := range []string{
			`UPDATE loans.application SET client_id = $2 WHERE client_id = $1`,
			`UPDATE loans.part p SET client_id = $2 WHERE client_id = $1 AND NOT EXISTS (SELECT FROM loans.part o WHERE o.application_id = p.application_id AND o.client_id = $2)`,
			`UPDATE loans.guarantor g SET client_id = $2 WHERE client_id = $1 AND NOT EXISTS (SELECT FROM loans.guarantor o WHERE o.application_id = g.application_id AND o.client_id = $2)`,
			`UPDATE loans.security SET client_id = $2 WHERE client_id = $1`} {
			if _, err := tx.Exec(ctx, sql, from, to); err != nil {
				return err
			}
		}
		return joinConnections(ctx, tx, r, from, to)
	})
	// A member stays in the group as long as a group loan with this member
	// waits or is approved.
	g.Bound = append(g.Bound, func(ctx context.Context, q database.Querier, group uuid.UUID, members []uuid.UUID) error {
		var number int64
		err := q.QueryRow(ctx, `
			SELECT coalesce(min(a.number), 0) FROM loans.application a JOIN loans.part p ON p.application_id = a.id
			WHERE a.client_id = $1 AND a.stage = ANY($2) AND p.client_id = ANY($3) AND p.answer IS DISTINCT FROM 'no'`, group, open, members).Scan(&number)
		if err == nil && number > 0 {
			err = problem("group_loan", fmt.Sprintf("a member is in the loan application %d of this group; change or end it first", number))
		}
		return err
	})
	joinLoans(c, g)
}

// Names gives the applications and loans among these keys as people call them.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, 'Loan application ' || number FROM loans.application WHERE id = ANY($1) UNION ALL SELECT id, 'Loan ' || number FROM loans.account WHERE id = ANY($1)`, ids)
}

func ptr[T any](v T) *T { return &v }
