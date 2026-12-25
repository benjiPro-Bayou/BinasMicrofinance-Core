package remittances

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// row is a remittance as it was written down, with how it ended.
type row struct {
	ID              uuid.UUID
	Version         int
	Office, User    uuid.UUID
	Account, Client uuid.UUID
	owed            uuid.UUID
	Currency        string
	Amount, Fee     decimal.Decimal
	Receipt         string
	reference       []byte
	found           []byte
	ReferenceEnd    string
	Receiver        string
	phone           []byte
	paper           []byte
	Note            *string
	Date, LastDay   day.Date
	Held            bool
	released        bool
	State           coreapi.RemittanceState
	entry           *uuid.UUID
	endOffice       *uuid.UUID
	endUser         *uuid.UUID
	endReceipt      *string
	endName         *string
	endPaperType    *string
	endPaper        []byte
	endReason       *string
	feeBack         *decimal.Decimal
	endDate         *day.Date
}

func rows(ctx context.Context, q database.Querier, rest string, args ...any) ([]row, error) {
	found, err := q.Query(ctx, `
		SELECT r.id, r.version, r.office_id, r.user_id, r.account_id, r.client_id, r.owed_id, r.currency, r.amount::numeric, r.fee::numeric, r.receipt, r.reference, r.reference_found, r.reference_end, r.receiver, r.phone, r.paper_found, r.note, r.business_date, r.last_day, r.held, r.released, r.state,
			e.entry_id, e.office_id, e.user_id, e.receipt, e.name, e.paper_type, e.paper, e.reason, e.fee_back::numeric, e.business_date
		FROM remittances.remittance r LEFT JOIN remittances.ending e ON e.remittance_id = r.id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(found, func(r pgx.CollectableRow) (x row, err error) {
		return x, r.Scan(&x.ID, &x.Version, &x.Office, &x.User, &x.Account, &x.Client, &x.owed, &x.Currency, &x.Amount, &x.Fee, &x.Receipt, &x.reference, &x.found, &x.ReferenceEnd, &x.Receiver, &x.phone, &x.paper, &x.Note, &x.Date, &x.LastDay, &x.Held, &x.released, &x.State,
			&x.entry, &x.endOffice, &x.endUser, &x.endReceipt, &x.endName, &x.endPaperType, &x.endPaper, &x.endReason, &x.feeBack, &x.endDate)
	})
}

// held gives one for a change, and keeps others waiting who want to change it.
func held(ctx context.Context, tx pgx.Tx, id uuid.UUID) (row, error) {
	list, err := rows(ctx, tx, `WHERE r.id = $1 FOR UPDATE OF r`, id)
	if err != nil {
		return row{}, err
	}
	if len(list) == 0 {
		return row{}, record.NotFound
	}
	return list[0], nil
}

// near: the branch that sent it or paid it is within reach.
func (x row) near(ctx context.Context) error {
	err := reach.Check(ctx, x.Office)
	if err != nil && x.endOffice != nil {
		err = reach.Check(ctx, *x.endOffice)
	}
	return err
}

func show(ctx context.Context, q database.Querier, k *personal.Keys, list []row) ([]coreapi.Remittance, error) {
	var about, users, offices []uuid.UUID
	for _, x := range list {
		about, users, offices = append(about, x.Account), append(users, x.User), append(offices, x.Office)
		if x.entry != nil {
			users, offices = append(users, *x.endUser), append(offices, *x.endOffice)
		}
	}
	senders, err := accounts.Parties(ctx, q, about)
	if err != nil {
		return nil, err
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, err
	}
	at, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	currencies, err := organisation.Currencies(ctx, q)
	if err != nil {
		return nil, err
	}
	places := map[string]int32{}
	for _, c := range currencies {
		places[c.Code] = int32(c.Decimals)
	}
	out := make([]coreapi.Remittance, len(list))
	for n, x := range list {
		text := func(d decimal.Decimal) string { return d.StringFixed(places[x.Currency]) }
		y := coreapi.Remittance{Id: x.ID, Version: x.Version, At: made(x.ID), Day: x.Date, LastDay: x.LastDay, Over: x.State == coreapi.RemittanceReady && x.LastDay.Before(today), Office: coreapi.Named{Id: x.Office, Name: at[x.Office]}, Teller: coreapi.Named{Id: x.User, Name: names[x.User]},
			Sender: senders[x.Account], Receiver: x.Receiver, Currency: x.Currency, Amount: text(x.Amount), Fee: text(x.Fee), Reference: "•••• •••• " + x.ReferenceEnd, State: x.State, Held: x.Held, Note: x.Note, Receipt: x.Receipt}
		if x.phone != nil {
			phone, err := k.Open(ctx, phonePlace, x.ID.String(), x.phone)
			if err != nil {
				return nil, err
			}
			hidden := phone.String()
			y.Phone = &hidden
		}
		if x.paper != nil {
			yes := true
			y.WithId = &yes
		}
		if x.entry != nil {
			e := coreapi.RemittanceEnd{At: made(*x.entry), Day: *x.endDate, Office: coreapi.Named{Id: *x.endOffice, Name: at[*x.endOffice]}, Teller: coreapi.Named{Id: *x.endUser, Name: names[*x.endUser]}, Receipt: *x.endReceipt, Name: x.endName, IdType: x.endPaperType, Reason: x.endReason}
			if x.endPaper != nil {
				paper, err := k.Open(ctx, paperPlace, x.ID.String(), x.endPaper)
				if err != nil {
					return nil, err
				}
				hidden := paper.String()
				e.IdNumber = &hidden
			}
			if x.State == coreapi.RemittanceReturned {
				fee := text(*x.feeBack)
				e.FeeBack = &fee
			}
			y.End = &e
		}
		out[n] = y
	}
	return out, nil
}

// List gives what branches sent and paid, the newest first.
func List(ctx context.Context, q database.Querier, k *personal.Keys, p coreapi.ListRemittancesParams) (out coreapi.RemittanceList, err error) {
	out.Items = []coreapi.Remittance{}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices := reach.List(ctx)
	if p.Office != nil {
		if err := reach.Check(ctx, *p.Office); err != nil {
			return out, err
		}
		offices = []uuid.UUID{*p.Office}
	}
	limit := listing.Limit(p.Limit)
	list, err := rows(ctx, q, `WHERE ($1::uuid[] IS NULL OR r.office_id = ANY($1) OR e.office_id = ANY($1)) AND ($2::uuid IS NULL OR r.id < $2) AND ($3::text IS NULL OR r.state = $3)
		AND ($4::boolean IS NULL OR (r.held AND r.state = 'ready') = $4) AND ($5::date IS NULL OR r.business_date >= $5) AND ($6::date IS NULL OR r.business_date <= $6)
		AND ($7::uuid IS NULL OR r.request_id = $7 OR e.request_id = $7) ORDER BY r.id DESC LIMIT $8`, offices, before, p.State, p.Held, p.From, p.Until, p.Request, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].ID}.Text()
	}
	out.Items, err = show(ctx, q, k, list)
	return out, err
}

// Get gives one. The branch that took the money can read the whole reference
// while nobody fetched it, so that the sender can hear it again.
func Get(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (out coreapi.Remittance, whole bool, err error) {
	list, err := rows(ctx, q, `WHERE r.id = $1`, id)
	if err != nil {
		return out, false, err
	}
	if len(list) == 0 {
		return out, false, record.NotFound
	}
	x := list[0]
	if err := x.near(ctx); err != nil {
		return out, false, err
	}
	all, err := show(ctx, q, k, list)
	if err != nil {
		return out, false, err
	}
	out = all[0]
	if x.State == coreapi.RemittanceReady && reach.Check(ctx, x.Office) == nil {
		reference, err := k.Open(ctx, referencePlace, id.String(), x.reference)
		if err != nil {
			return out, false, err
		}
		out.Reference, whole = grouped(reference.Reveal()), true
	}
	return out, whole, nil
}

// Find looks for one by its whole reference, wherever it was sent.
func Find(ctx context.Context, q database.Querier, k *personal.Keys, reference string) (*coreapi.Remittance, error) {
	list, err := rows(ctx, q, `WHERE r.reference_found = $1`, k.SearchValue(referencePlace, plain(reference)))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	all, err := show(ctx, q, k, list)
	if err != nil {
		return nil, err
	}
	if all[0].State == coreapi.RemittanceReady {
		all[0].Receiver, all[0].Phone, all[0].Note = hint(all[0].Receiver), nil, nil
	}
	return &all[0], nil
}

// made is the time in a key of version 7.
func made(id uuid.UUID) time.Time {
	var ms int64
	for _, b := range id[:6] {
		ms = ms<<8 | int64(b)
	}
	return time.UnixMilli(ms).UTC()
}
