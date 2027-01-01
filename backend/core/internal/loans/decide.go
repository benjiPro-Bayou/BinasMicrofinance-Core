package loans

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// seen gives an application of an office that the person may see.
func seen(ctx context.Context, q database.Querier, id uuid.UUID) (*application, error) {
	a, err := load(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, record.NotFound
	}
	return a, reach.Check(ctx, a.office)
}

// Approve is the yes to a loan. All checks are made again when the second
// person says yes, so what changed in between counts. committee: the credit
// committee says it, and it may go above the amount that one person decides.
func Approve(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, in coreapi.LoanApproval, committee bool) (int, error) {
	in.Condition = text(in.Condition)
	if err := record.Texts(map[string]*string{"condition": in.Condition}); err != nil {
		return 0, err
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	before, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if before.decided() {
		return 0, errDecided
	}
	if before.stage != coreapi.StageChecks {
		return 0, errStage
	}
	a := *before
	a.parts = slices.Clone(before.parts)
	a.payoutOn, a.firstOn, a.condition, a.committee = in.PayoutOn, in.FirstOn, in.Condition, committee
	if a.payoutOn.Before(r.BusinessDate) {
		return 0, httpapi.Wrong("payout_on", "date_wrong", "this day is over")
	}
	if r.BusinessDate.AddMonths(12).Before(a.payoutOn) {
		return 0, httpapi.Wrong("payout_on", "date_wrong", "this is more than a year away")
	}
	f, err := factsOf(ctx, tx, r.BusinessDate, a)
	if err != nil {
		return 0, err
	}
	places := map[uuid.UUID]int{}
	for n, x := range in.Amounts {
		field := fmt.Sprintf("amounts.%d.", n)
		at := slices.IndexFunc(a.parts, func(p part) bool { return p.client == x.ClientId })
		if at < 0 {
			return 0, httpapi.Wrong(field+"client_id", "not_a_member", "this client is not in the application")
		}
		if _, twice := places[x.ClientId]; twice {
			return 0, httpapi.Wrong(field+"client_id", "row_twice", "this member is there twice")
		}
		places[x.ClientId] = n
		sum, err := money.Parse(x.Amount, f.currency)
		if err != nil {
			return 0, httpapi.Wrong(field+"amount", "too_many_decimals", fmt.Sprintf("at most %d digits after the point", f.currency.Decimals()))
		}
		v, p := sum.Decimal(), &a.parts[at]
		if !v.IsPositive() {
			return 0, httpapi.Wrong(field+"amount", "field_wrong", "this must be more than zero")
		}
		if v.GreaterThan(p.asked) && !f.policy.AboveAsked {
			return 0, httpapi.Wrong(field+"amount", "above_asked", "this product does not allow more than the client asked for")
		}
		p.approved = &v
	}
	if len(places) != len(a.parts) {
		return 0, httpapi.Wrong("amounts", "member_missing", "each member needs an amount; to leave one out, change the application")
	}
	if err := f.look(ctx, tx, k, &a); err != nil {
		return 0, err
	}
	if err := f.work(ctx, tx, &a, func(n int, name string) string {
		if name == "amount" {
			return fmt.Sprintf("amounts.%d.amount", places[a.parts[n].client])
		}
		return name
	}); err != nil {
		return 0, err
	}
	l, err := look(ctx, tx, &a, &f)
	if err != nil {
		return 0, err
	}
	if stop := l.has(coreapi.CheckStops); stop != nil {
		says := stop.Says
		if stop.Client != nil {
			says = stop.Client.Name + ": " + says
		}
		return 0, problem(stop.code, says)
	}
	if higher := l.has(coreapi.CheckHigher); higher != nil && !committee {
		return 0, problem("committee_needed", higher.Says)
	}
	if err := moves(ctx, tx, r, a); err != nil {
		return 0, err
	}
	until := r.BusinessDate.Add(f.rules.OfferDays)
	a.stage, a.stageOn, a.approvedOn, a.offerUntil = coreapi.StageOffer, r.BusinessDate, &r.BusinessDate, &until
	return a.save(ctx, tx, r, before, in.Condition)
}

// moves tells the rules for checkers how much money a yes is about.
func moves(ctx context.Context, q database.Querier, r change.Record, a application) error {
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return err
	}
	if a.currency == home.GroupCurrency {
		r.Moves(a.total())
	} else {
		r.Moves(change.Unvalued)
	}
	return nil
}

// noneOut refuses to end what is paid out already, also when it is only for
// some members of a group.
func noneOut(ctx context.Context, q database.Querier, id uuid.UUID) error {
	done, err := paidParts(ctx, q, id)
	if err == nil && len(done) > 0 {
		err = problem("loan_paid_out", "some loans of this application are paid out already")
	}
	return err
}

// Move puts an application into another stage before the decision, gives it to
// somebody else, or takes the yes back.
func Move(ctx context.Context, tx pgx.Tx, r change.Record, id uuid.UUID, in coreapi.LoanStageInput) (int, error) {
	in.Reason = text(in.Reason)
	if err := record.Texts(map[string]*string{"reason": in.Reason}); err != nil {
		return 0, err
	}
	before, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	a := *before
	if to := coreapi.LoanStage(in.Stage); a.stage != to {
		if a.decided() {
			if err := noneOut(ctx, tx, id); err != nil {
				return 0, err
			}
			if in.Reason == nil {
				return 0, httpapi.Wrong("reason", "field_missing", "say why the yes is taken back")
			}
			a.parts = slices.Clone(before.parts)
			a.forget()
			a.approvedOn, a.offerUntil, a.condition, a.committee = nil, nil, nil, false
		}
		a.stage, a.stageOn = to, r.BusinessDate
	} else if a.owner == in.OwnerId {
		return 0, httpapi.Wrong("stage", "stage_same", "it is in this stage already, and this person works on it")
	}
	if a.owner != in.OwnerId {
		if err := organisation.OfficerFor(ctx, tx, "owner_id", in.OwnerId, a.office); err != nil {
			return 0, err
		}
		a.owner = in.OwnerId
	}
	return a.save(ctx, tx, r, before, in.Reason)
}

// End rejects an application or withdraws it. What was approved and answered
// stays to be read, and counts in no limit any more.
func End(ctx context.Context, tx pgx.Tx, r change.Record, id uuid.UUID, in coreapi.LoanApplicationEnd) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	before, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if err := noneOut(ctx, tx, id); err != nil {
		return 0, err
	}
	a := *before
	a.stage, a.stageOn, a.reason = coreapi.LoanStage(in.How), r.BusinessDate, &in.Reason
	return a.save(ctx, tx, r, before, &in.Reason)
}

// SecurityStays refuses a change of a thing that would leave approved loans
// without the security they were approved with.
func SecurityStays(ctx context.Context, tx pgx.Tx, client, item uuid.UUID) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	var needs decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(s.amount), 0) FROM loans.security s JOIN loans.application a ON a.id = s.application_id WHERE s.item_id = $1 AND a.id IN (SELECT application_id FROM loans.binding)`, item).Scan(&needs); err != nil || needs.IsZero() {
		return err
	}
	thing, err := thingOf(ctx, tx, client, item)
	if err != nil {
		return err
	}
	if thing != nil && thing.Status == coreapi.CollateralHere {
		if lending, err := decimal.NewFromString(thing.Lending); err != nil || !lending.LessThan(needs) {
			return err
		}
	}
	return problem("security_in_use", "approved loans need "+needs.String()+" of this security")
}
