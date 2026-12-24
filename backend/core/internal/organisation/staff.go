package organisation

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

const mobilePlace = "organisation.employee.mobile"

func show(ctx context.Context, k *personal.Keys, e *store.Employee) error {
	if e.Sealed == nil {
		return nil
	}
	t, err := k.Open(ctx, mobilePlace, e.Id.String(), e.Sealed)
	if err != nil {
		return err
	}
	e.Mobile = t.String()
	return nil
}

func Employees(ctx context.Context, q database.Querier, k *personal.Keys, p coreapi.ListEmployeesParams) (coreapi.EmployeeList, error) {
	name, id, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return coreapi.EmployeeList{}, err
	}
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return coreapi.EmployeeList{}, err
	}
	f := store.EmployeeFilter{Words: listing.Words(p.Search), Mobiles: [][]byte{}, Below: p.Below, AfterName: name, AfterID: id, Date: date, Within: reach.List(ctx)}
	if p.Status != nil {
		s := string(*p.Status)
		f.Status = &s
	}
	if p.Search != nil {
		countries, err := store.Countries(ctx, q)
		if err != nil {
			return coreapi.EmployeeList{}, err
		}
		for _, c := range countries {
			if number, ok := phone(c.Rules, *p.Search); ok {
				f.Mobiles = append(f.Mobiles, k.SearchValue(mobilePlace, number))
			}
		}
	}
	limit := listing.Limit(p.Limit)
	list, err := store.Employees(ctx, q, f, limit+1)
	if err != nil {
		return coreapi.EmployeeList{}, err
	}
	answer := coreapi.EmployeeList{Items: []coreapi.Employee{}}
	if len(list) > limit {
		list = list[:limit]
		last := list[limit-1]
		answer.Next = listing.Cursor{Sort: strings.ToLower(last.FirstName + " " + last.LastName), ID: last.Id}.Text()
	}
	for _, e := range list {
		if err := show(ctx, k, &e); err != nil {
			return coreapi.EmployeeList{}, err
		}
		answer.Items = append(answer.Items, e.Employee)
	}
	answer.Count, err = store.CountEmployees(ctx, q, f, listing.MostCounted)
	return answer, err
}

func Employee(ctx context.Context, q database.Querier, k *personal.Keys, id uuid.UUID) (coreapi.Employee, error) {
	e, err := employee(ctx, q, id)
	if err != nil {
		return coreapi.Employee{}, err
	}
	if e == nil {
		return coreapi.Employee{}, errNotFound
	}
	return e.Employee, show(ctx, k, e)
}

// employee gives nothing when there is no such person. The number stays sealed.
func employee(ctx context.Context, q database.Querier, id uuid.UUID) (*store.Employee, error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := store.Employees(ctx, q, store.EmployeeFilter{ID: &id, Words: []string{}, Mobiles: [][]byte{}, Date: date}, 1)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// kept is what the audit trail keeps of a member of staff: the number sealed.
type kept struct {
	coreapi.Employee
	MobileSealed string `json:"mobile_sealed,omitempty"`
}

func SaveEmployee(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record, id uuid.UUID, in coreapi.EmployeeInput) (int, error) {
	if err := start(ctx, tx, id, in.Version); err != nil {
		return 0, err
	}
	in.ExternalId = noEmpty(in.ExternalId)
	if err := texts(map[string]*string{"first_name": &in.FirstName, "last_name": &in.LastName, "external_id": in.ExternalId}); err != nil {
		return 0, err
	}
	old, err := employee(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if old != nil {
		if err := reach.Check(ctx, old.Office.Id); err != nil {
			return 0, err
		}
	}
	if in.Status == coreapi.EmployeeInputStatusActive || old == nil || old.Office.Id != in.OfficeId {
		if _, err := openOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
			return 0, err
		}
	}
	if in.Status == coreapi.EmployeeInputStatusInactive && old != nil {
		manages, err := store.Manages(ctx, tx, id)
		if err != nil {
			return 0, err
		}
		if manages {
			return 0, problem(http.StatusConflict, "is_manager", "choose another manager for the office first")
		}
	}

	var sealed, search []byte
	switch {
	case in.Mobile == nil && old != nil:
		sealed = old.Sealed
		if search, err = store.MobileSearch(ctx, tx, id); err != nil {
			return 0, err
		}
	case noEmpty(in.Mobile) != nil:
		o, err := office(ctx, tx, in.OfficeId)
		if err != nil {
			return 0, err
		}
		rules, err := country(ctx, tx, o.CountryCode)
		if err != nil {
			return 0, err
		}
		number, ok := phone(rules.Rules, *in.Mobile)
		if !ok {
			return 0, httpapi.Wrong("mobile", "phone_form", "this is not a phone number")
		}
		if sealed, err = k.Seal(mobilePlace, id.String(), personal.New(number)); err != nil {
			return 0, err
		}
		search = k.SearchValue(mobilePlace, number)
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.employee", ID: id, Office: in.OfficeId}, in.Version, func() (*kept, error) {
		e, err := employee(ctx, tx, id)
		if err != nil || e == nil {
			return nil, err
		}
		if err := show(ctx, k, e); err != nil {
			return nil, err
		}
		return &kept{e.Employee, base64.StdEncoding.EncodeToString(e.Sealed)}, nil
	}, func() error { return store.SaveEmployee(ctx, tx, c.ID, id, in, sealed, search) })
}

// CountEmployees counts the staff who work here now.
func CountEmployees(ctx context.Context, q database.Querier) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FROM organisation.employee WHERE status = 'active'`).Scan(&n)
	return n, err
}
