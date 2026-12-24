package calculation

import (
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/day"
)

type Period string

const (
	Daily     Period = "daily"
	Monthly   Period = "monthly"
	Quarterly Period = "quarterly"
	Yearly    Period = "yearly"
	AtTheEnd  Period = "end"
)

// Savings holds the terms of an account whose balance stays the same between
// two postings.
type Savings struct {
	Balance  decimal.Decimal
	Rate     decimal.Decimal // percent for one year
	From     day.Date
	Until    day.Date
	YearDays int // 360, 365, or 0 for the real length of the year
	// Compounded: how often earned interest earns interest itself.
	Compounded Period
	// Posted: how often interest is paid into the account.
	Posted   Period
	Tax      decimal.Decimal // percent of the interest
	Decimals int32
	HalfEven bool
}

// Posting is interest that is paid into the account.
type Posting struct {
	// Date is the first day on which the money itself earns. The day end of
	// the day before books it.
	Date      day.Date
	Interest  decimal.Decimal
	Taxes     []decimal.Decimal // each tax by itself
	Tax       decimal.Decimal   // all of them
	Overdraft decimal.Decimal   // interest that the client pays
	Balance   decimal.Decimal
}

// longest is how many days one calculation can go through.
const longest = 366 * 50

// Interest gives each posting of an account that nobody uses in between.
func Interest(s Savings) ([]Posting, error) {
	if s.Balance.IsNegative() || !s.From.Before(s.Until) {
		return nil, errTerms
	}
	rule := Rule{Bands: []Band{{Rate: s.Rate}}, Basis: EachDay, Compounded: s.Compounded, Posted: s.Posted, YearDays: s.YearDays,
		Taxes: []decimal.Decimal{s.Tax}, Rounding: Rounding{s.Decimals, s.HalfEven}}
	list, e, balance, err := Statement([]Version{{s.From, rule}}, s.From, s.Until, []Movement{{s.From, s.Balance}})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || list[len(list)-1].Date != s.Until {
		_, last := rule.post(e, balance)
		list = append(list, last)
	}
	return list, nil
}

func ends(p Period, month int, full bool) bool {
	switch p {
	case Daily:
		return true
	case Monthly:
		return full
	case Quarterly:
		return full && month%3 == 0
	case Yearly:
		return full && month%12 == 0
	}
	return false
}
