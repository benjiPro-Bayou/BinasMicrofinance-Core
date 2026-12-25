package deaths

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]death, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.client_id, d.office_id, d.died_on, d.told_by, d.family, d.relation, d.note, d.files, d.state, d.reason, d.written_at, d.written_on, d.went, d.version FROM deaths.death d `+rest, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (d death, err error) {
		return d, r.Scan(&d.Id, &d.client, &d.office, &d.DiedOn, &d.told, &d.family, &d.relation, &d.note, &d.files, &d.State, &d.reason, &d.WrittenAt, &d.written, &d.went, &d.version)
	})
	if err != nil {
		return nil, err
	}
	var who, places []uuid.UUID
	for _, d := range list {
		who, places = append(who, d.client), append(places, d.office)
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	offices, err := organisation.OfficeNames(ctx, q, places)
	for n := range list {
		d := &list[n]
		d.Client, d.Office = coreapi.Named{Id: d.client, Name: names[d.client]}, coreapi.Named{Id: d.office, Name: offices[d.office]}
	}
	return list, err
}

func claims(ctx context.Context, q database.Querier, id uuid.UUID) ([]claim, error) {
	rows, err := q.Query(ctx, `SELECT loan_id, payer, claim, asked_on, answered_on, paid::numeric, movement_id, note FROM deaths.loan WHERE death_id = $1 ORDER BY loan_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x claim, err error) {
		return x, r.Scan(&x.loan, &x.payer, &x.state, &x.asked, &x.answered, &x.paid, &x.movement, &x.note)
	})
}

// List gives the cases, the newest first.
func List(ctx context.Context, q database.Querier, p coreapi.ListDeathsParams) (out coreapi.DeathList, err error) {
	out.Items = []coreapi.Death{}
	where, args := `WHERE ($1::uuid[] IS NULL OR d.office_id = ANY($1))`, []any{reach.List(ctx)}
	and := func(sql string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args)))
	}
	if p.State != nil {
		and(`d.state = ?`, *p.State)
	}
	if p.Client != nil {
		and(`d.client_id = ?`, *p.Client)
	}
	if p.Below != nil {
		below, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		and(`d.office_id = ANY(?)`, below)
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if after != nil {
		and(`d.id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+fmt.Sprintf(` ORDER BY d.id DESC LIMIT %d`, limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	for _, d := range list {
		out.Items = append(out.Items, d.Death)
	}
	return out, nil
}

func see(ctx context.Context, q database.Querier, id uuid.UUID) (*death, error) {
	list, err := read(ctx, q, `WHERE d.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, record.NotFound
	}
	return &list[0], reach.Check(ctx, list[0].office)
}

// HasFile says whether a paper belongs to a case that this person sees.
func HasFile(ctx context.Context, q database.Querier, id, file uuid.UUID) (bool, error) {
	if _, err := see(ctx, q, id); err != nil {
		return false, err
	}
	return files.Belongs(ctx, q, Record, id, file)
}

// Get gives a case with everything that is still to do.
func (m *Module) Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.DeathFull, err error) {
	d, err := see(ctx, q, id)
	if err != nil {
		return out, err
	}
	if d.loans, err = claims(ctx, q, id); err != nil {
		return out, err
	}
	out = coreapi.DeathFull{Death: d.Death, Version: d.version, ToldBy: d.told, Family: d.family, Relation: d.relation, Note: d.note, Reason: d.reason, Went: d.gone(), Files: []coreapi.File{}, Loans: []coreapi.DeathLoan{}, Accounts: []coreapi.DeathAccount{},
		Guarantees: []coreapi.DeathGuarantee{}, Holds: []string{}}
	facts, err := files.Facts(ctx, q, d.files)
	if err != nil {
		return out, err
	}
	for _, f := range d.files {
		out.Files = append(out.Files, facts[f])
	}
	if err := d.showLoans(ctx, q, &out); err != nil || d.State != coreapi.DeathOpen {
		return out, err
	}
	mine, err := accounts.OfClient(ctx, q, d.client, id, d.DiedOn)
	if err != nil {
		return out, err
	}
	others, err := loans.Guarantees(ctx, q, d.client)
	if err != nil {
		return out, err
	}
	var who []uuid.UUID
	for _, a := range mine {
		who = append(who, a.Owners...)
	}
	for _, g := range others {
		who = append(who, g.Client)
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return out, err
	}
	for _, a := range mine {
		x := coreapi.DeathAccount{Account: a.Account, Out: a.Out, Owners: []coreapi.Named{}}
		for _, o := range a.Owners {
			x.Owners = append(x.Owners, coreapi.Named{Id: o, Name: names[o]})
		}
		out.Accounts = append(out.Accounts, x)
	}
	for _, g := range others {
		out.Guarantees = append(out.Guarantees, coreapi.DeathGuarantee{LoanId: g.Loan, Number: g.Number, Client: coreapi.Named{Id: g.Client, Name: names[g.Client]}})
	}
	out.Holds, err = m.Clients.Left(ctx, q, d.client)
	return out, err
}

func (d *death) showLoans(ctx context.Context, q database.Querier, out *coreapi.DeathFull) error {
	var ids []uuid.UUID
	for _, x := range d.loans {
		ids = append(ids, x.loan)
	}
	shown, err := loans.Shown(ctx, q, ids)
	if err != nil {
		return err
	}
	stopped, err := loans.StoppedLoans(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, x := range d.loans {
		s := stopped[x.loan]
		l := coreapi.DeathLoan{Loan: shown[x.loan], StoppedOn: s.On, Owed: s.Owed, Payer: x.payer}
		if x.state != nil {
			l.Claim = &coreapi.DeathClaim{State: *x.state, AskedOn: *x.asked, AnsweredOn: x.answered, Note: x.note}
			if x.paid != nil {
				text := x.paid.StringFixed(s.Places)
				l.Claim.Paid = &text
			}
		}
		if l.Guarantors, err = loans.Guarantors(ctx, q, s.Over); err != nil {
			return err
		}
		out.Loans = append(out.Loans, l)
	}
	return nil
}
