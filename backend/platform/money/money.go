// Package money holds exact amounts. There are no floating point numbers in
// Binas Core: an amount is a decimal number together with its currency, and
// a result that has more decimals than the currency allows can only become an
// amount again by rounding it on purpose.
package money

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"
)

// Limits that match the database domain platform.amount.
const (
	MaxDecimals      = 6
	maxIntegerDigits = 18
)

var (
	ErrFormat     = errors.New("money: not a plain decimal number")
	ErrTooPrecise = errors.New("money: more decimals than the currency allows")
	ErrTooLarge   = errors.New("money: number is too large")
	ErrCurrency   = errors.New("money: currency is not valid")
	ErrMixed      = errors.New("money: amounts have different currencies")
	ErrShares     = errors.New("money: shares are not valid")
)

// Rounding says what happens to a value exactly in the middle.
type Rounding string

const (
	// HalfUp rounds 0.125 to 0.13 and -0.125 to -0.13.
	HalfUp Rounding = "half_up"
	// HalfEven rounds to the even neighbour: 0.125 to 0.12, 0.135 to 0.14.
	HalfEven Rounding = "half_even"
)

var codePattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Currency is set up in the portal; nothing about a currency is fixed in code.
type Currency struct {
	code     string
	decimals int32
	rounding Rounding
}

func NewCurrency(code string, decimals int, rounding Rounding) (Currency, error) {
	if !codePattern.MatchString(code) {
		return Currency{}, fmt.Errorf("%w: code %q", ErrCurrency, code)
	}
	if decimals < 0 || decimals > MaxDecimals {
		return Currency{}, fmt.Errorf("%w: %d decimals", ErrCurrency, decimals)
	}
	if rounding != HalfUp && rounding != HalfEven {
		return Currency{}, fmt.Errorf("%w: rounding %q", ErrCurrency, rounding)
	}
	return Currency{code: code, decimals: int32(decimals), rounding: rounding}, nil
}

func (c Currency) Code() string       { return c.code }
func (c Currency) Decimals() int      { return int(c.decimals) }
func (c Currency) Rounding() Rounding { return c.rounding }
func (c Currency) Valid() bool        { return c.code != "" }

// Amount is an exact amount in one currency. The zero Amount has no currency
// and is refused by every operation.
type Amount struct {
	value    decimal.Decimal
	currency Currency
}

var numberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// ParseDecimal reads a plain number such as "-12.50". Exponents, signs in
// front of positive numbers, spaces and thousands separators are refused.
func ParseDecimal(text string) (decimal.Decimal, error) {
	if len(text) > 48 || !numberPattern.MatchString(text) {
		return decimal.Decimal{}, ErrFormat
	}
	return decimal.NewFromString(text)
}

// Parse reads an amount and refuses one with more decimals than the currency.
func Parse(text string, currency Currency) (Amount, error) {
	value, err := ParseDecimal(text)
	if err != nil {
		return Amount{}, err
	}
	return FromDecimal(value, currency)
}

// FromDecimal makes an amount and never rounds: use Calculation.Round for that.
func FromDecimal(value decimal.Decimal, currency Currency) (Amount, error) {
	if !currency.Valid() {
		return Amount{}, ErrCurrency
	}
	if !value.Equal(value.Truncate(currency.decimals)) {
		return Amount{}, fmt.Errorf("%w: %s allows %d", ErrTooPrecise, currency.code, currency.decimals)
	}
	if value.Abs().GreaterThanOrEqual(decimal.New(1, maxIntegerDigits)) {
		return Amount{}, ErrTooLarge
	}
	return Amount{value: value, currency: currency}, nil
}

func Zero(currency Currency) Amount { return Amount{currency: currency} }

func (a Amount) Currency() Currency       { return a.currency }
func (a Amount) Decimal() decimal.Decimal { return a.value }
func (a Amount) IsZero() bool             { return a.value.IsZero() }
func (a Amount) IsPositive() bool         { return a.value.IsPositive() }
func (a Amount) IsNegative() bool         { return a.value.IsNegative() }
func (a Amount) Neg() Amount              { return Amount{value: a.value.Neg(), currency: a.currency} }

// String always shows all decimals of the currency: 12.5 ETB is "12.50".
func (a Amount) String() string { return a.value.StringFixed(a.currency.decimals) }

func (a Amount) same(b Amount) error {
	if !a.currency.Valid() || !b.currency.Valid() {
		return ErrCurrency
	}
	if a.currency.code != b.currency.code {
		return fmt.Errorf("%w: %s and %s", ErrMixed, a.currency.code, b.currency.code)
	}
	return nil
}

func (a Amount) Add(b Amount) (Amount, error) {
	if err := a.same(b); err != nil {
		return Amount{}, err
	}
	return FromDecimal(a.value.Add(b.value), a.currency)
}

func (a Amount) Sub(b Amount) (Amount, error) { return a.Add(b.Neg()) }

// Compare gives -1, 0 or 1.
func (a Amount) Compare(b Amount) (int, error) {
	if err := a.same(b); err != nil {
		return 0, err
	}
	return a.value.Cmp(b.value), nil
}

// Calculation is a result on its way to an amount, for example interest. It
// keeps its extra decimals until somebody calls Round.
type Calculation struct {
	value    decimal.Decimal
	currency Currency
}

// Times starts a calculation, for example with a rate or a number of days.
func (a Amount) Times(factor decimal.Decimal) Calculation {
	return Calculation{value: a.value.Mul(factor), currency: a.currency}
}

func (c Calculation) Times(factor decimal.Decimal) Calculation {
	c.value = c.value.Mul(factor)
	return c
}

// calculationDecimals is the precision kept by a division.
const calculationDecimals = 20

func (c Calculation) Over(divisor decimal.Decimal) (Calculation, error) {
	if divisor.IsZero() {
		return Calculation{}, errors.New("money: division by zero")
	}
	c.value = c.value.DivRound(divisor, calculationDecimals)
	return c, nil
}

func (c Calculation) Decimal() decimal.Decimal { return c.value }

// Round makes an amount with the rounding rule of the currency.
func (c Calculation) Round() (Amount, error) {
	if c.currency.rounding == HalfEven {
		return FromDecimal(c.value.RoundBank(c.currency.decimals), c.currency)
	}
	return FromDecimal(c.value.Round(c.currency.decimals), c.currency)
}

// Split divides an amount by shares and loses nothing: the parts always add up
// to the amount. The smallest units left over go to the largest remainders,
// and to the first part when two are equal.
func (a Amount) Split(shares ...int64) ([]Amount, error) {
	if !a.currency.Valid() {
		return nil, ErrCurrency
	}
	total := decimal.Zero
	for _, s := range shares {
		if s < 0 {
			return nil, ErrShares
		}
		total = total.Add(decimal.NewFromInt(s))
	}
	if total.IsZero() {
		return nil, ErrShares
	}
	units := a.value.Shift(a.currency.decimals)
	parts := make([]decimal.Decimal, len(shares))
	remainders := make([]decimal.Decimal, len(shares))
	left := units
	for i, s := range shares {
		quotient, remainder := units.Mul(decimal.NewFromInt(s)).QuoRem(total, 0)
		parts[i], remainders[i] = quotient, remainder.Abs()
		left = left.Sub(quotient)
	}
	one := decimal.NewFromInt(int64(left.Sign()))
	for !left.IsZero() {
		best := -1
		for i := range remainders {
			if shares[i] > 0 && (best < 0 || remainders[i].GreaterThan(remainders[best])) {
				best = i
			}
		}
		parts[best] = parts[best].Add(one)
		remainders[best] = decimal.NewFromInt(-1)
		left = left.Sub(one)
	}
	result := make([]Amount, len(parts))
	for i, p := range parts {
		result[i] = Amount{value: p.Shift(-a.currency.decimals), currency: a.currency}
	}
	return result, nil
}

// MarshalJSON writes the amount as text, because many programs read a JSON
// number as a floating point number and lose cents.
func (a Amount) MarshalJSON() ([]byte, error) {
	if !a.currency.Valid() {
		return nil, ErrCurrency
	}
	return json.Marshal(struct {
		Amount   string `json:"amount"`
		Currency string `json:"currency"`
	}{a.String(), a.currency.code})
}
