package money

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/shopspring/decimal"
)

func currency(t *testing.T, code string, decimals int, r Rounding) Currency {
	t.Helper()
	c, err := NewCurrency(code, decimals, r)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func amount(t *testing.T, text string, c Currency) Amount {
	t.Helper()
	a, err := Parse(text, c)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return a
}

func TestParse(t *testing.T) {
	etb, jpy, kwd := currency(t, "ETB", 2, HalfUp), currency(t, "JPY", 0, HalfUp), currency(t, "KWD", 3, HalfUp)
	cases := []struct {
		text string
		c    Currency
		want string
		err  error
	}{
		{"12.5", etb, "12.50", nil},
		{"-0.01", etb, "-0.01", nil},
		{"12.500", etb, "12.50", nil},
		{"12.505", etb, "", ErrTooPrecise},
		{"100", jpy, "100", nil},
		{"100.5", jpy, "", ErrTooPrecise},
		{"1.234", kwd, "1.234", nil},
		{"999999999999999999.99", etb, "999999999999999999.99", nil},
		{"1000000000000000000", etb, "", ErrTooLarge},
		{"1e5", etb, "", ErrFormat},
		{"1e999999999", etb, "", ErrFormat},
		{"1,000.00", etb, "", ErrFormat},
		{"+5", etb, "", ErrFormat},
		{" 5", etb, "", ErrFormat},
		{"05", etb, "", ErrFormat},
		{".5", etb, "", ErrFormat},
		{"NaN", etb, "", ErrFormat},
		{"", etb, "", ErrFormat},
		{"5", Currency{}, "", ErrCurrency},
	}
	for _, c := range cases {
		got, err := Parse(c.text, c.c)
		if !errors.Is(err, c.err) || (err == nil && got.String() != c.want) {
			t.Errorf("Parse(%q %s) = %v, %v; want %q, %v", c.text, c.c.Code(), got, err, c.want, c.err)
		}
	}
}

func TestCurrenciesDoNotMix(t *testing.T) {
	a := amount(t, "1", currency(t, "ETB", 2, HalfUp))
	b := amount(t, "1", currency(t, "USD", 2, HalfUp))
	if _, err := a.Add(b); !errors.Is(err, ErrMixed) {
		t.Errorf("Add: %v", err)
	}
	if _, err := a.Compare(b); !errors.Is(err, ErrMixed) {
		t.Errorf("Compare: %v", err)
	}
	if _, err := a.Add(Amount{}); !errors.Is(err, ErrCurrency) {
		t.Errorf("Add without currency: %v", err)
	}
}

func TestTenCentsTenTimes(t *testing.T) {
	etb := currency(t, "ETB", 2, HalfUp)
	sum := Zero(etb)
	for range 10 {
		var err error
		if sum, err = sum.Add(amount(t, "0.10", etb)); err != nil {
			t.Fatal(err)
		}
	}
	if sum.String() != "1.00" {
		t.Errorf("got %s", sum)
	}
}

func TestRounding(t *testing.T) {
	cases := []struct {
		amount, factor string
		rounding       Rounding
		want           string
	}{
		{"0.25", "0.5", HalfUp, "0.13"},
		{"-0.25", "0.5", HalfUp, "-0.13"},
		{"0.25", "0.5", HalfEven, "0.12"},
		{"0.27", "0.5", HalfEven, "0.14"},
		{"100.00", "0.12345", HalfUp, "12.35"},
	}
	for _, c := range cases {
		a := amount(t, c.amount, currency(t, "ETB", 2, c.rounding))
		got, err := a.Times(decimal.RequireFromString(c.factor)).Round()
		if err != nil || got.String() != c.want {
			t.Errorf("%s x %s (%s) = %s, %v; want %s", c.amount, c.factor, c.rounding, got, err, c.want)
		}
	}
}

func TestSplit(t *testing.T) {
	etb := currency(t, "ETB", 2, HalfUp)
	got, err := amount(t, "100", etb).Split(1, 1, 1)
	if err != nil || got[0].String() != "33.34" || got[1].String() != "33.33" || got[2].String() != "33.33" {
		t.Errorf("got %v, %v", got, err)
	}
	if got, _ := amount(t, "0.05", etb).Split(0, 1, 1); !got[0].IsZero() {
		t.Errorf("a share of zero got money: %v", got)
	}
	if _, err := amount(t, "1", etb).Split(0, 0); !errors.Is(err, ErrShares) {
		t.Errorf("no shares: %v", err)
	}
}

func TestSplitNeverLosesACent(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		c := currency(t, "ETB", random.IntN(4), HalfUp)
		a, err := FromDecimal(decimal.New(random.Int64N(2_000_000_000_000)-1_000_000_000_000, -c.decimals), c)
		if err != nil {
			t.Fatal(err)
		}
		shares := make([]int64, 1+random.IntN(12))
		for i := range shares {
			shares[i] = random.Int64N(1000)
		}
		shares[0]++
		parts, err := a.Split(shares...)
		if err != nil {
			t.Fatal(err)
		}
		sum := Zero(c)
		for _, p := range parts {
			if sum, err = sum.Add(p); err != nil {
				t.Fatal(err)
			}
		}
		if !sum.value.Equal(a.value) {
			t.Fatalf("%s split %v adds up to %s", a, shares, sum)
		}
	}
}

func TestJSONIsText(t *testing.T) {
	got, err := json.Marshal(amount(t, "1250.5", currency(t, "ETB", 2, HalfUp)))
	if err != nil || string(got) != `{"amount":"1250.50","currency":"ETB"}` {
		t.Errorf("got %s, %v", got, err)
	}
}
