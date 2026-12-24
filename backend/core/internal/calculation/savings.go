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
}

type Posting struct {
	Date     day.Date
	Interest decimal.Decimal
	Tax      decimal.Decimal
	Balance  decimal.Decimal
}

// Interest gives each posting. Interest is counted for each day and rounded
// only when it is posted.
func Interest(s Savings) ([]Posting, error) {
	if s.Balance.IsNegative() || s.Rate.IsNegative() || !s.From.Before(s.Until) || s.Decimals < 0 || DaysBetween(s.From, s.Until) > 366*50 {
		return nil, errTerms
	}
	var out []Posting
	balance, earned, waiting := s.Balance, decimal.Zero, decimal.Zero
	month := 0
	for at := s.From; at.Before(s.Until); {
		// To the end of this day or, when nothing changes in between, of the
		// month since the account began.
		next := at.Add(1)
		if s.Compounded != Daily {
			next = After(s.From, month+1, Months)
			if s.Until.Before(next) {
				next = s.Until
			}
		}
		waiting = waiting.Add(balance.Add(earned).Mul(s.Rate).Div(hundred).Mul(YearPart(at, next, s.YearDays)).Round(places))
		at = next
		full := at == After(s.From, month+1, Months)
		if full {
			month++
		}
		last := !at.Before(s.Until)
		if last || ends(s.Compounded, month, full) {
			earned, waiting = earned.Add(waiting), decimal.Zero
		}
		if last || ends(s.Posted, month, full) {
			p := Posting{Date: at, Interest: earned.Add(waiting).Round(s.Decimals)}
			p.Tax = p.Interest.Mul(s.Tax).Div(hundred).Round(s.Decimals)
			balance = balance.Add(p.Interest).Sub(p.Tax)
			p.Balance = balance
			earned, waiting = decimal.Zero, decimal.Zero
			out = append(out, p)
		}
	}
	return out, nil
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
