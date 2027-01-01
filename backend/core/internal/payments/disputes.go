package payments

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func disputes(ctx context.Context, q database.Querier, rest string, args ...any) ([]coreapi.PartnerDispute, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT d.id, d.version, d.payment_id, d.arrival_id, coalesce(p.reference, a.reference), d.partner_id, d.office_id, d.raised_by, d.reason, coalesce(p.currency, a.currency), d.amount::numeric, d.about, d.partner_reference,
			d.opened_on, d.last_date, d.outcome IS NULL AND d.last_date < $1, d.owner_id, d.outcome, d.outcome_note, d.closed_on
		FROM payments.dispute d LEFT JOIN payments.payment p ON p.id = d.payment_id LEFT JOIN payments.arrival a ON a.id = d.arrival_id `+rest, append([]any{today}, args...)...)
	if err != nil {
		return nil, err
	}
	var ids, who []uuid.UUID
	var amounts []decimal.Decimal
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (d coreapi.PartnerDispute, err error) {
		var amount decimal.Decimal
		err = r.Scan(&d.Id, &d.Version, &d.Payment, &d.Arrival, &d.Reference, &d.Partner.Id, &d.Office.Id, &d.RaisedBy, &d.Reason, &d.Currency, &amount, &d.About, &d.PartnerReference,
			&d.OpenedOn, &d.LastDate, &d.Late, &d.Owner.Id, &d.Outcome, &d.OutcomeNote, &d.ClosedOn)
		ids, who, amounts = append(ids, d.Office.Id, d.Owner.Id), append(who, d.Partner.Id), append(amounts, amount)
		return d, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.RecordNames(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	partner, err := partners.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	places, err := places(ctx, q)
	for n := range list {
		d := &list[n]
		d.Office.Name, d.Owner.Name, d.Partner.Name, d.Amount = names[d.Office.Id], names[d.Owner.Id], partner[d.Partner.Id], amounts[n].StringFixed(places[d.Currency])
	}
	return list, err
}

// Disputes gives those that are open, the first last day on top, or those that
// ended.
func Disputes(ctx context.Context, q database.Querier, p coreapi.ListPartnerDisputesParams) (out coreapi.PartnerDisputeList, err error) {
	sort, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	out.Items, err = disputes(ctx, q, `WHERE ($2::uuid[] IS NULL OR d.office_id = ANY($2)) AND ($3::uuid IS NULL OR d.partner_id = $3) AND ($4::uuid IS NULL OR coalesce(d.payment_id, d.arrival_id) = $4)
		AND ($5::boolean IS NULL OR (d.outcome IS NOT NULL) = $5) AND ($6::uuid IS NULL OR (d.last_date, d.id) > ($7::date, $6)) ORDER BY d.last_date, d.id LIMIT $8`,
		reach.List(ctx), p.Partner, p.About, p.Closed, before, orNone(sort), limit+1)
	if err != nil {
		return out, err
	}
	if out.Items == nil {
		out.Items = []coreapi.PartnerDispute{}
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		out.Next = listing.Cursor{Sort: last.LastDate.String(), ID: last.Id}.Text()
	}
	return out, nil
}

// Dispute gives one.
func Dispute(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.PartnerDispute, error) {
	d, err := readDispute(ctx, q, id)
	if err != nil {
		return coreapi.PartnerDispute{}, err
	}
	if d == nil {
		return coreapi.PartnerDispute{}, record.NotFound
	}
	return *d, reach.Check(ctx, d.Office.Id)
}

func readDispute(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.PartnerDispute, error) {
	list, err := disputes(ctx, q, `WHERE d.id = $2`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

var disputeRules = map[string]error{"dispute_open": problem("dispute_there", "a dispute about this payment is open already")}

// SaveDispute opens one, or gives it another last day and owner.
func SaveDispute(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PartnerDisputeInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	in.PartnerReference = orNone(value(in.PartnerReference))
	if err := record.Texts(map[string]*string{"about": in.About, "partner_reference": in.PartnerReference}); err != nil {
		return 0, err
	}
	if in.LastDate.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("last_date", "due_past", "the last day is today or later")
	}
	read := func() (*coreapi.PartnerDispute, error) { return readDispute(ctx, tx, id) }
	if in.Version > 0 {
		d, err := read()
		if err != nil {
			return 0, err
		}
		if d == nil {
			return 0, record.NotFound
		}
		if err := reach.Check(ctx, d.Office.Id); err != nil {
			return 0, err
		}
		if d.Outcome != nil {
			return 0, problem("dispute_ended", "this dispute has ended")
		}
		if err := organisation.OfficerFor(ctx, tx, "owner_id", in.OwnerId, d.Office.Id); err != nil {
			return 0, err
		}
		return record.Save(ctx, tx, c, audit.Line{Record: DisputeRecord, ID: id, Office: d.Office.Id}, in.Version, disputeRules, read, func() error {
			done, err := tx.Exec(ctx, `UPDATE payments.dispute SET last_date = $3, owner_id = $4, partner_reference = $5, change_id = $6, version = version + 1 WHERE id = $1 AND version = $2 AND outcome IS NULL`,
				id, in.Version, in.LastDate, in.OwnerId, in.PartnerReference, c.ID)
			if err == nil && done.RowsAffected() == 0 {
				err = record.ErrVersion
			}
			return err
		})
	}
	for field, there := range map[string]bool{"raised_by": in.RaisedBy != nil, "reason": in.Reason != nil, "amount": in.Amount != nil, "about": in.About != nil} {
		if !there {
			return 0, httpapi.Wrong(field, "field_missing", "a new dispute needs this")
		}
	}
	if (in.Payment == nil) == (in.Arrival == nil) {
		return 0, httpapi.Wrong("payment", "field_missing", "a dispute is about one payment, or about money that came")
	}
	var partner, office uuid.UUID
	var currency string
	var most decimal.Decimal
	if in.Payment != nil {
		p, err := held(ctx, tx, *in.Payment)
		if err != nil {
			return 0, err
		}
		if p.State == coreapi.PayFailed {
			return 0, problem("payment_not_paid", "this payment came back already")
		}
		partner, office, currency, most = p.Partner, p.Home, p.Currency, p.Arrives.Sub(p.Returned)
	} else {
		list, err := arrivals(ctx, tx, `WHERE id = $1 FOR UPDATE`, *in.Arrival)
		if err != nil {
			return 0, err
		}
		if len(list) == 0 {
			return 0, record.NotFound
		}
		a := list[0]
		partner, office, currency, most = a.Partner.Id, a.Office.Id, a.Currency, a.amount.Sub(a.returned)
	}
	if err := reach.Check(ctx, office); err != nil {
		return 0, err
	}
	money, amount, err := currencyOf(ctx, tx, currency, *in.Amount)
	if err != nil {
		return 0, err
	}
	if amount.GreaterThan(most) {
		return 0, tooMuch(currency + " " + most.StringFixed(int32(money.Decimals())))
	}
	if err := organisation.OfficerFor(ctx, tx, "owner_id", in.OwnerId, office); err != nil {
		return 0, err
	}
	return record.Save(ctx, tx, c, audit.Line{Record: DisputeRecord, ID: id, Office: office}, 0, disputeRules, read, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO payments.dispute (id, version, payment_id, arrival_id, partner_id, office_id, raised_by, reason, amount, about, partner_reference, opened_on, last_date, owner_id, change_id)
			VALUES ($1, 1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, id, in.Payment, in.Arrival, partner, office, in.RaisedBy, in.Reason, amount, in.About, in.PartnerReference, c.BusinessDate, in.LastDate, in.OwnerId, c.ID)
		return err
	})
}

// EndDispute writes down how it ended. It moves no money.
func EndDispute(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PartnerDisputeEnd) (int, error) {
	if err := record.Texts(map[string]*string{"note": &in.Note}); err != nil {
		return 0, err
	}
	read := func() (*coreapi.PartnerDispute, error) { return readDispute(ctx, tx, id) }
	d, err := read()
	if err != nil {
		return 0, err
	}
	if d == nil {
		return 0, record.NotFound
	}
	if err := reach.Check(ctx, d.Office.Id); err != nil {
		return 0, err
	}
	if d.Outcome != nil {
		return 0, problem("dispute_ended", "this dispute has ended")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: DisputeRecord, ID: id, Office: d.Office.Id}, in.Version, nil, read, func() error {
		done, err := tx.Exec(ctx, `UPDATE payments.dispute SET outcome = $3, outcome_note = $4, closed_on = $5, change_id = $6, version = version + 1 WHERE id = $1 AND version = $2 AND outcome IS NULL`, id, in.Version, in.Outcome, in.Note, c.BusinessDate, c.ID)
		if err == nil && done.RowsAffected() == 0 {
			err = record.ErrVersion
		}
		return err
	})
}
