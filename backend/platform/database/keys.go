package database

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Among gives the condition that a key is one of some, with its values, as the
// first part of a question. One or two keys are written out: the database then
// keeps its plan. For a list it makes a new plan each time, and that took
// longer than the reading itself in every payment.
func Among(column string, ids []uuid.UUID) (string, []any) {
	switch len(ids) {
	case 1:
		return column + ` IN ($1, $2)`, []any{ids[0], ids[0]}
	case 2:
		return column + ` IN ($1, $2)`, []any{ids[0], ids[1]}
	}
	return column + ` = ANY($1)`, []any{ids}
}

// plainKeys sends and reads keys as their 16 bytes. Without it, each key is
// first written as text and then read again.
func plainKeys(_ context.Context, c *pgx.Conn) error {
	m := c.TypeMap()
	m.TryWrapEncodePlanFuncs = append([]pgtype.TryWrapEncodePlanFunc{func(value any) (pgtype.WrappedEncodePlanNextSetter, any, bool) {
		if id, is := value.(uuid.UUID); is {
			return &encodeKey{}, sentKey(id), true
		}
		return nil, nil, false
	}}, m.TryWrapEncodePlanFuncs...)
	m.TryWrapScanPlanFuncs = append([]pgtype.TryWrapScanPlanFunc{func(target any) (pgtype.WrappedScanPlanNextSetter, any, bool) {
		if id, is := target.(*uuid.UUID); is {
			return &scanKey{}, (*readKey)(id), true
		}
		return nil, nil, false
	}}, m.TryWrapScanPlanFuncs...)
	return nil
}

type sentKey uuid.UUID

func (k sentKey) UUIDValue() (pgtype.UUID, error) { return pgtype.UUID{Bytes: k, Valid: true}, nil }

type readKey uuid.UUID

// ScanUUID leaves the key as it is when there is none, as before.
func (k *readKey) ScanUUID(v pgtype.UUID) error {
	if v.Valid {
		*k = v.Bytes
	}
	return nil
}

type encodeKey struct{ next pgtype.EncodePlan }

func (p *encodeKey) SetNext(next pgtype.EncodePlan) { p.next = next }

func (p *encodeKey) Encode(value any, buf []byte) ([]byte, error) {
	return p.next.Encode(sentKey(value.(uuid.UUID)), buf)
}

type scanKey struct{ next pgtype.ScanPlan }

func (p *scanKey) SetNext(next pgtype.ScanPlan) { p.next = next }

func (p *scanKey) Scan(src []byte, target any) error {
	return p.next.Scan(src, (*readKey)(target.(*uuid.UUID)))
}
