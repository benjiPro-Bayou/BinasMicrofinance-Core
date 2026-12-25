// Package day holds a calendar day without a time, such as the business date.
//
// The business date and the real time are two different facts and are always
// saved apart: work after midnight can still belong to the business date of
// the day before. Days are stored in the Gregorian calendar. The Ethiopian
// calendar is only a way to show them, never a way to store them.
package day

import (
	"database/sql/driver"
	"fmt"
	"time"
)

type Date struct{ t time.Time }

func Parse(text string) (Date, error) {
	t, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return Date{}, fmt.Errorf("day %q: the form is YYYY-MM-DD", text)
	}
	return Date{t}, nil
}

func (d Date) IsZero() bool   { return d.t.IsZero() }
func (d Date) String() string { return d.t.Format(time.DateOnly) }

// Words is the day as people read it, for example 7 Jul 2027.
func (d Date) Words() string { return d.t.Format("2 Jan 2006") }

func (d Date) Add(days int) Date     { return Date{d.t.AddDate(0, 0, days)} }
func (d Date) Before(o Date) bool    { return d.t.Before(o.t) }
func (d Date) Weekday() time.Weekday { return d.t.Weekday() }
func (d Date) Year() int             { return d.t.Year() }

// Parts gives the year, the month and the day of the month.
func (d Date) Parts() (year, month, date int) { return d.t.Year(), int(d.t.Month()), d.t.Day() }

// DaysTo gives the days until another day, less than none when it was before.
func (d Date) DaysTo(o Date) int { return int(o.t.Sub(d.t) / (24 * time.Hour)) }

// AddMonths goes some months on. The 31st becomes the last day of a shorter
// month.
func (d Date) AddMonths(n int) Date {
	first := time.Date(d.t.Year(), d.t.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return Date{first.AddDate(0, 0, min(d.t.Day(), last)-1)}
}

// YearsTo gives the full years until another day, such as an age.
func (d Date) YearsTo(o Date) int {
	years := o.t.Year() - d.t.Year()
	if o.t.Month() < d.t.Month() || o.t.Month() == d.t.Month() && o.t.Day() < d.t.Day() {
		years--
	}
	return years
}

func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Date) UnmarshalText(b []byte) (err error) {
	*d, err = Parse(string(b))
	return err
}

// Scan and Value let the database driver read and write a date column.
func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		*d = Date{time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC)}
		return nil
	case string:
		return d.UnmarshalText([]byte(v))
	}
	return fmt.Errorf("day: cannot read %T", src)
}

func (d Date) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return d.t, nil
}

// Bind reads a day from the address of a request.
func (d *Date) Bind(text string) error { return d.UnmarshalText([]byte(text)) }
