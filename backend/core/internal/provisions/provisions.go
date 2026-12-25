// Package provisions puts money aside for loans that may not be paid back. At
// the end of a month the day end writes down how every loan stands and works
// out both ways: by late days, as the authority says, and the expected loss in
// three stages (IFRS 9). The institution chooses which one is booked.
package provisions

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

// Record is how the audit trail calls the provisions of one month.
const Record = "provisions.month"

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "provisions.month.view", Kind: action.View, Text: "See the provisions for loans"},
		{Name: "provisions.month.again", Kind: action.Change, Text: "Work the provisions of a month out again"},
		{Name: "provisions.entry.make", Kind: action.Money, Text: "Book the provisions of a month"},
		{Name: "provisions.rule.view", Kind: action.View, Text: "See which provision is booked and when"},
		{Name: "provisions.rule.save", Kind: action.Change, Text: "Change which provision is booked and when"},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errBooked  = problem("provisions_booked", "the provisions of this month are booked already")
	errWorking = problem("provisions_working", "the provisions are being worked out; look again in some minutes")
	errWithout = problem("provisions_without", "for some loans no rule says what is put aside")
	errLater   = problem("provisions_later", "a later month is booked already")
)

// first counts until somebody changes it. The rule of the regulator is booked
// first, as was decided with the feature list.
var first = coreapi.ProvisionSetting{Way: coreapi.ProvisionRegulator, Calendar: coreapi.ProvisionGregorian}

// Setting says which way is booked, and when.
func Setting(ctx context.Context, q database.Querier) (s coreapi.ProvisionSetting, err error) {
	err = q.QueryRow(ctx, `SELECT way, take_back, calendar, version FROM provisions.setting`).Scan(&s.Way, &s.TakeBack, &s.Calendar, &s.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return first, nil
	}
	return s, err
}

func SaveSetting(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.ProvisionSetting) (int, error) {
	return record.Save(ctx, tx, c, audit.Line{Record: "provisions.rule"}, in.Version, map[string]error{"setting_pkey": record.Changed}, func() (*map[string]any, error) {
		s, err := Setting(ctx, tx)
		if err != nil || s.Version == 0 {
			return nil, err
		}
		return &map[string]any{"name": "Provisions", "what is booked": wayNames[s.Way], "taken back on the first day of the next month": s.TakeBack, "months": s.Calendar}, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO provisions.setting (way, take_back, calendar, change_id, version) VALUES ($1, $2, $3, $4, $5::integer + 1)`,
			`UPDATE provisions.setting SET way = $1, take_back = $2, calendar = $3, change_id = $4, version = version + 1 WHERE version = $5`, in.Way, in.TakeBack, in.Calendar, c.ID)
	})
}

var wayNames = map[coreapi.ProvisionWay]string{coreapi.ProvisionRegulator: "The rule of the regulator", coreapi.ProvisionOwn: "The own estimate (IFRS 9)"}

// Ends says whether a month ends on this day. The last day of the year of the
// institution counts always, because the year cannot end without provisions.
func Ends(ctx context.Context, q database.Querier, on day.Date) (bool, error) {
	s, err := Setting(ctx, q)
	if err != nil {
		return false, err
	}
	if monthEnds(s.Calendar, on) {
		return true, nil
	}
	top, err := organisation.TopOffice(ctx, q)
	if err != nil {
		return false, err
	}
	codes, err := organisation.CountryCodes(ctx, q, []uuid.UUID{top})
	if err != nil {
		return false, err
	}
	country, err := organisation.CountryOf(ctx, q, codes[top])
	_, month, date := on.Add(1).Parts()
	return country.Rules.YearStart == fmt.Sprintf("%02d-%02d", month, date), err
}

func monthEnds(calendar coreapi.ProvisionSettingCalendar, on day.Date) bool {
	if calendar == coreapi.ProvisionGregorian {
		_, _, date := on.Add(1).Parts()
		return date == 1
	}
	month, date := ethiopian(on.Add(1))
	// The five or six days of the thirteenth month belong to the twelfth.
	return date == 1 && month != 13
}

// newMillennium is the first day of the Ethiopian year 2000.
var newMillennium, _ = day.Parse("2007-09-12")

// ethiopian gives the month and the day in the Ethiopian calendar. Twelve
// months have 30 days. The rest of the year is the thirteenth, with one day
// more before a year that can be divided by four.
func ethiopian(d day.Date) (month, date int) {
	const four = 4*365 + 1
	n := (newMillennium.DaysTo(d)%four + four) % four // the years 2000, 2001, 2002 and 2003
	if n = n - min(n/365, 3)*365; n == 365 {
		return 13, 6
	}
	return n/30 + 1, n%30 + 1
}

// month is one end of a month as the database keeps it.
type month struct {
	id        uuid.UUID
	ends      day.Date
	state     coreapi.ProvisionMonthState
	way       *coreapi.ProvisionWay
	takenBack *bool
	bookedOn  *day.Date
	version   int
}

const monthColumns = `m.id, m.ends_on, m.state, m.way, m.taken_back, m.booked_on, m.version`

func months(ctx context.Context, q database.Querier, rest string, args ...any) ([]month, error) {
	rows, err := q.Query(ctx, `SELECT `+monthColumns+` FROM provisions.month m `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m month, err error) {
		return m, r.Scan(&m.id, &m.ends, &m.state, &m.way, &m.takenBack, &m.bookedOn, &m.version)
	})
}

func oneMonth(ctx context.Context, q database.Querier, id uuid.UUID, lock string) (month, error) {
	list, err := months(ctx, q, `WHERE m.id = $1 `+lock, id)
	if err == nil && len(list) == 0 {
		err = record.NotFound
	}
	if err != nil {
		return month{}, err
	}
	return list[0], nil
}

// Names gives the months among these keys as people call them.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, 'Provisions of ' || ends_on FROM provisions.month WHERE id = ANY($1)`, ids)
}

func (m month) name() string { return "Provisions of " + m.ends.String() }

// place is where a sum belongs in the books.
type place struct {
	office           uuid.UUID
	currency         string
	account, expense uuid.UUID
}

type stand map[place]decimal.Decimal

func stands(ctx context.Context, q database.Querier, sql string, args ...any) (stand, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := stand{}
	var p place
	var amount decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&p.office, &p.currency, &p.account, &p.expense, &amount}, func() error {
		out[p] = out[p].Add(amount)
		return nil
	})
	return out, err
}

// before is what earlier months left in the books. It is nothing when the last
// one was taken back.
func before(ctx context.Context, q database.Querier, m month) (stand, error) {
	return stands(ctx, q, `
		SELECT b.office_id, b.currency, b.account_id, b.expense_id, b.amount::numeric FROM provisions.booked b
		WHERE b.month_id = (SELECT CASE WHEN taken_back THEN NULL ELSE id END FROM provisions.month WHERE state = 'booked' AND ends_on < $1 ORDER BY ends_on DESC LIMIT 1)`, m.ends)
}

func wanted(ctx context.Context, q database.Querier, m month, way coreapi.ProvisionWay) (stand, error) {
	return stands(ctx, q, `SELECT office_id, currency, account_id, expense_id, sum(amount)::numeric FROM provisions.sum WHERE month_id = $1 AND way = $2 AND amount > 0 GROUP BY 1, 2, 3, 4`, m.id, way)
}
