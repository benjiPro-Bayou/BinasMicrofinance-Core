package organisation

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
)

func Funds(ctx context.Context, q database.Querier) ([]coreapi.Fund, error) {
	return store.Funds(ctx, q)
}

func SaveFund(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.FundInput) (int, error) {
	if err := start(ctx, tx, id, in.Version); err != nil {
		return 0, err
	}
	in.ExternalId = noEmpty(in.ExternalId)
	if err := texts(map[string]*string{"name": &in.Name, "external_id": in.ExternalId}); err != nil {
		return 0, err
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.fund", ID: id}, in.Version, func() (*coreapi.Fund, error) {
		list, err := store.Funds(ctx, tx)
		return one(list, err, func(f coreapi.Fund) bool { return f.Id == id })
	}, func() error { return store.SaveFund(ctx, tx, c.ID, id, in) })
}

func PaymentTypes(ctx context.Context, q database.Querier) ([]coreapi.PaymentType, error) {
	return store.PaymentTypes(ctx, q)
}

var paymentCode = regexp.MustCompile(`^[A-Z0-9]{2,10}$`)

func SavePaymentType(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.PaymentTypeInput) (int, error) {
	if err := start(ctx, tx, id, in.Version); err != nil {
		return 0, err
	}
	in.Code, in.Description = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Description)
	if err := texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	if !paymentCode.MatchString(in.Code) {
		return 0, httpapi.Wrong("code", "code_form", "a code has 2 to 10 letters or digits")
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.payment_type", ID: id}, in.Version, func() (*coreapi.PaymentType, error) {
		list, err := store.PaymentTypes(ctx, tx)
		return one(list, err, func(p coreapi.PaymentType) bool { return p.Id == id })
	}, func() error { return store.SavePaymentType(ctx, tx, c.ID, id, in) })
}

func Holidays(ctx context.Context, q database.Querier, p coreapi.ListHolidaysParams) (coreapi.HolidayList, error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return coreapi.HolidayList{}, err
	}
	f := store.HolidayFilter{From: date, Date: date}
	if p.From != nil {
		f.From = *p.From
	}
	sort, id, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return coreapi.HolidayList{}, err
	}
	if id != nil {
		after, err := day.Parse(sort)
		if err != nil {
			return coreapi.HolidayList{}, listing.ErrCursor
		}
		f.AfterDay, f.AfterID = &after, id
	}
	limit := listing.Limit(p.Limit)
	list, err := store.Holidays(ctx, q, f, limit+1)
	answer := coreapi.HolidayList{Items: list}
	if len(list) > limit {
		last := list[limit-1]
		answer.Items, answer.Next = list[:limit], listing.Cursor{Sort: last.FirstDay.String(), ID: last.Id}.Text()
	}
	return answer, err
}

func SaveHoliday(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.HolidayInput) (int, error) {
	if err := start(ctx, tx, id, in.Version); err != nil {
		return 0, err
	}
	in.Description = strings.TrimSpace(in.Description)
	if err := texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	if in.LastDay.Before(in.FirstDay) || in.FirstDay.Add(60).Before(in.LastDay) {
		return 0, httpapi.Wrong("last_day", "days_wrong", "a holiday ends on its first day or up to 60 days later")
	}
	if (in.MovesTo == coreapi.HolidayMoveChosenDate) != (in.ChosenDate != nil) || in.ChosenDate != nil && !in.LastDay.Before(*in.ChosenDate) {
		return 0, httpapi.Wrong("chosen_date", "chosen_date_wrong", "choose a day after the holiday")
	}
	if _, err := openOffice(ctx, tx, "office_id", in.OfficeId); err != nil {
		return 0, err
	}
	read := func() (*coreapi.Holiday, error) {
		list, err := store.Holidays(ctx, tx, store.HolidayFilter{ID: &id, Date: c.BusinessDate}, 1)
		return one(list, err, func(coreapi.Holiday) bool { return true })
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.holiday", ID: id, Office: in.OfficeId}, in.Version, read,
		func() error { return store.SaveHoliday(ctx, tx, c.ID, id, in) })
}

// SettingName is a switch that the code asks for.
type SettingName string

const (
	TransactionsOnHolidays SettingName = "transactions_on_holidays"
	ShowAddressFields      SettingName = "show_address_fields"
)

type settingDefinition struct {
	name   SettingName
	text   string
	normal bool
	fixed  bool // always on, for everybody to see, and nobody can change it
}

var settings = []settingDefinition{
	{"maker_checker", "Every change needs a second person", true, true},
	{"code_at_sign_in", "Staff enter a code at every sign in", true, true},
	{TransactionsOnHolidays, "Allow payments on a day off", false, false},
	{ShowAddressFields, "Show address fields in forms", true, false},
}

func Settings(ctx context.Context, q database.Querier) ([]coreapi.Setting, error) {
	saved, err := store.Settings(ctx, q)
	if err != nil {
		return nil, err
	}
	list := make([]coreapi.Setting, 0, len(settings))
	for _, d := range settings {
		s := coreapi.Setting{Name: string(d.name), Text: d.text, On: d.normal}
		if d.fixed {
			s.Fixed = &d.fixed
		} else if v, ok := saved[s.Name]; ok {
			if err := json.Unmarshal(v.Value, &s.On); err != nil {
				return nil, err
			}
			s.Version = v.Version
		}
		list = append(list, s)
	}
	return list, nil
}

// SettingIsOn gives the value of one switch.
func SettingIsOn(ctx context.Context, q database.Querier, name SettingName) (bool, error) {
	list, err := Settings(ctx, q)
	s, err := one(list, err, func(s coreapi.Setting) bool { return s.Name == string(name) })
	if err != nil {
		return false, err
	}
	if s == nil {
		return false, errNotFound
	}
	return s.On, nil
}

func SaveSetting(ctx context.Context, tx pgx.Tx, c change.Record, name string, in coreapi.SettingInput) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	read := func() (*coreapi.Setting, error) {
		list, err := Settings(ctx, tx)
		return one(list, err, func(s coreapi.Setting) bool { return s.Name == name })
	}
	old, err := read()
	if err != nil {
		return 0, err
	}
	if old == nil {
		return 0, errNotFound
	}
	if old.Fixed != nil {
		return 0, problem(http.StatusConflict, "setting_fixed", "this setting is always on")
	}
	value, err := json.Marshal(in.On)
	if err != nil {
		return 0, err
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.setting"}, in.Version, read,
		func() error { return store.SaveSetting(ctx, tx, c.ID, name, value, in.Version) })
}
