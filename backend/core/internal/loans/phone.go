package loans

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Wish is a loan that a client takes on the phone. No staff decides it: the
// rules to which two persons agreed do. All checks of other loans are made.
type Wish struct {
	Loan, Client, Product, Officer, Account uuid.UUID
	Amount, Language, Note                  string
	Count                                   *int
	Income                                  decimal.Decimal // in a month
}

// ErrTerms: the client read other facts than those that count now.
var ErrTerms = problem("loan_terms_changed", "the facts of this loan are others now; read them again")

// wished makes an application that is ready to be paid out, with the facts for
// the client. Nothing is kept yet.
func wished(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, w Wish) (a application, f facts, terms string, err error) {
	income := w.Income.String()
	a, f, err = form(ctx, q, k, today, nil, coreapi.LoanApplicationInput{ClientId: w.Client, OfficerId: w.Officer, ProductId: w.Product, Count: w.Count, PayoutOn: today, Note: &w.Note, Files: []uuid.UUID{},
		Members: []coreapi.LoanMemberInput{{ClientId: w.Client, Amount: w.Amount, Income: &income}}, Guarantors: []coreapi.LoanGuarantorInput{}, Security: []coreapi.LoanSecurityInput{}})
	if err != nil {
		return a, f, "", err
	}
	p := &a.parts[0]
	sum := p.asked
	p.approved = &sum
	l, err := look(ctx, q, &a, &f)
	if err != nil {
		return a, f, "", err
	}
	for _, result := range []coreapi.LoanCheckResult{coreapi.CheckStops, coreapi.CheckHigher} {
		if no := l.has(result); no != nil {
			return a, f, "", problem("phone_loan_refused", "this loan is not possible now: "+no.Says)
		}
	}
	a.stage, a.approvedOn, a.offerUntil = coreapi.StageReady, &today, &today
	sheet, err := sheet(ctx, q, k, &a, *p, w.Language)
	if err != nil {
		return a, f, "", err
	}
	yes, readOut := coreapi.SaidYes, false
	p.answer, p.answeredOn, p.language, p.readOut, p.facts = &yes, &today, &sheet.Language, &readOut, &sheet
	kept, err := json.Marshal(struct {
		Contract any
		Cost     []coreapi.LoanFactsLine
		Know     []coreapi.LoanFactsLine
		Account  uuid.UUID
	}{p.contract, sheet.Cost, sheet.GoodToKnow, w.Account})
	if err != nil {
		return a, f, "", err
	}
	print := sha256.Sum256(kept)
	return a, f, hex.EncodeToString(print[:]), nil
}

// PhoneFacts gives the facts of a loan that a client may take, and a print of
// them that the yes names.
func PhoneFacts(ctx context.Context, q database.Querier, k *personal.Keys, today day.Date, w Wish) (coreapi.LoanFacts, string, error) {
	a, _, terms, err := wished(ctx, q, k, today, w)
	if err != nil {
		return coreapi.LoanFacts{}, "", err
	}
	return *a.parts[0].facts, terms, nil
}

// PayOutPhone gives a client the loan at once. What is due is taken from the
// account that got the money.
func (m *Module) PayOutPhone(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, w Wish, terms string) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	a, f, now, err := wished(ctx, tx, k, c.BusinessDate, w)
	if err != nil {
		return err
	}
	if now != terms {
		return ErrTerms
	}
	if a.id, err = uuid.NewV7(); err != nil {
		return err
	}
	said := "The client took the loan on the phone"
	if _, err := a.save(ctx, tx, c, nil, &said); err != nil {
		return err
	}
	before, err := load(ctx, tx, a.id)
	if err != nil {
		return err
	}
	a.number, a.version = before.number, before.version
	a.parts[0].facts.Number, a.parts[0].facts.Version = before.number, before.version
	signed := []uuid.UUID{w.Client}
	l, err := m.open(ctx, tx, c, &a, &f, a.parts[0], coreapi.LoanPayoutMemberInput{ClientId: w.Client, LoanId: w.Loan, AccountId: w.Account, Automatic: ptr(true), SignedBy: &signed}, "", w.Note)
	if err != nil {
		return err
	}
	if err := worth(ctx, tx, c, f.currency, l.amount); err != nil {
		return err
	}
	a.stage = coreapi.StagePaid
	_, err = a.save(ctx, tx, c, before, &said)
	return err
}

// GiveBack takes a new loan back as its client asks on the phone.
func (m *Module) GiveBack(ctx context.Context, tx pgx.Tx, c change.Record, client, id uuid.UUID, why string) error {
	var now int
	err := tx.QueryRow(ctx, `SELECT version FROM loans.account WHERE id = $1 AND client_id = $2 FOR UPDATE`, id, client).Scan(&now)
	if errors.Is(err, pgx.ErrNoRows) {
		return record.NotFound
	}
	if err != nil {
		return err
	}
	_, err = m.Cancel(ctx, tx, c, id, coreapi.LoanCancelInput{Version: now, Reason: why, SignedBy: &[]uuid.UUID{client}})
	return err
}

// GiveBackUntil is the last day for that, or nothing.
func GiveBackUntil(ctx context.Context, q database.Querier, id uuid.UUID) (*day.Date, error) {
	l, err := one(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if err := whole(ctx, q, []*loan{l}); err != nil {
		return nil, err
	}
	rules, err := Rules(ctx, q)
	if err != nil {
		return nil, err
	}
	today := l.cancelUntil(rules)
	if today == nil || len(l.happened()) > 0 {
		return nil, nil
	}
	return today, nil
}

// OneStand is how a loan stands for the rules of the next one.
type OneStand struct {
	ID       uuid.UUID
	Client   uuid.UUID
	Number   string
	Running  bool
	Late     bool
	WellPaid bool // paid back, and not late
	Owed     decimal.Decimal
}

// HowStand gives some loans as they stand this morning.
func HowStand(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]OneStand, error) {
	return howStand(ctx, q, `id = ANY($1)`, ids)
}

// LateOf says whether a client is late with any loan, or has one that was
// written off.
func LateOf(ctx context.Context, q database.Querier, client uuid.UUID) (bool, error) {
	list, err := howStand(ctx, q, `client_id = $1`, client)
	for _, s := range list {
		if s.Late {
			return true, nil
		}
	}
	return false, err
}

func howStand(ctx context.Context, q database.Querier, which string, arg any) ([]OneStand, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, number, status = 'active', status = 'active' AND past > 0 OR status = 'written_off' AND claim > 0, status = 'closed' AND coalesce(well_paid, false),
		CASE WHEN status = 'active' THEN principal ELSE 0 END::numeric FROM loans.account WHERE `+which, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s OneStand, err error) {
		return s, r.Scan(&s.ID, &s.Client, &s.Number, &s.Running, &s.Late, &s.WellPaid, &s.Owed)
	})
}

// NumberOf says which loan the next one of a client is.
func NumberOf(ctx context.Context, q database.Querier, client uuid.UUID) (int, error) {
	all, err := loanNumbers(ctx, q, []uuid.UUID{client})
	return all[client], err
}

// RunningOf gives those of some loans that an office still has.
func RunningOf(ctx context.Context, q database.Querier, office uuid.UUID, ids []uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id FROM loans.account WHERE id = ANY($1) AND office_id = $2 AND status = 'active' ORDER BY id LIMIT $3`, ids, office, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Shares pays a running loan with a part of what came in. What is more than
// the whole loan costs today stays with the client.
func (m *Module) Shares(ctx context.Context, tx pgx.Tx, c change.Record, id, account uuid.UUID, sum decimal.Decimal) error {
	l, err := one(ctx, tx, id)
	if err != nil || l.status != coreapi.LoanRuns {
		return err
	}
	places := int32(l.currency.Decimals())
	can, _, err := m.Accounts.ForLoans(ctx, tx, c, []uuid.UUID{account})
	if err != nil {
		return err
	}
	if sum = decimal.Min(sum, can[account]).Truncate(places); !sum.IsPositive() {
		return nil
	}
	what := coreapi.LoanCloses
	ends, err := Payment(ctx, tx, id, coreapi.PreviewLoanPaymentParams{What: &what}, nil)
	if err != nil {
		return err
	}
	in := coreapi.LoanPaymentInput{What: coreapi.LoanPays, On: c.BusinessDate, Amount: sum.StringFixed(places), AccountId: account, Note: ptr("A share of what came in"), SignedBy: &[]uuid.UUID{l.client}}
	if ends.Close != nil {
		all, err := decimal.NewFromString(*ends.Close)
		if err != nil {
			return err
		}
		if !sum.LessThan(all) {
			in.What, in.Amount = coreapi.LoanCloses, *ends.Close
		}
	}
	if err := tx.QueryRow(ctx, `SELECT version FROM loans.account WHERE id = $1 FOR UPDATE`, id).Scan(&in.Version); err != nil {
		return err
	}
	if _, err := m.Pay(ctx, tx, c, id, in); err != nil {
		return fmt.Errorf("the share of loan %s: %w", l.number, err)
	}
	return nil
}

// CheckPhone says whether a product can be given on the phone: to one person,
// and without anything that somebody must look at.
func CheckPhone(p products.LoanPolicy) (why string) {
	switch {
	case p.Type == "group":
		return "it is for groups"
	case p.GuaranteePercent.IsPositive():
		return "it needs guarantors"
	case p.SecurityPercent.IsPositive():
		return "it needs security"
	case p.FromPay:
		return "the employer pays it"
	case p.BureauCheck:
		return "it needs a report of the credit bureau"
	case p.ScoreLeast > 0:
		return "it needs a score that somebody judges by hand"
	}
	return ""
}
