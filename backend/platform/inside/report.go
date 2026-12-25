package inside

import (
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/platform/sheet"
)

// What the core asks from the report program.

// ReportLimit is how long one report may take in the database.
const ReportLimit = 2 * time.Minute

// The most rows of a report on the screen, in a file and while trying.
const (
	RowsOnScreen = 1000
	RowsInFile   = 20000
	RowsInLarge  = 200000 // a second person said yes
	RowsOnTrial  = 100
)

type ReportOrder struct {
	// Key opens the offices of this run in the database, for a few minutes.
	Key     uuid.UUID     `json:"key"`
	Query   string        `json:"query"`
	Choices ReportChoices `json:"choices"`
	// Rows is how many rows come back. Totals names the columns that have a
	// total, which is of all rows.
	Rows   int      `json:"rows"`
	Totals []string `json:"totals"`
	// Hidden names the columns that show only their last four digits.
	Hidden []string `json:"hidden,omitempty"`
	// Large: a second person agreed to a file with more rows.
	Large bool `json:"large,omitempty"`
	// File is empty, "excel" or "csv". Heading stands above the table.
	File    string       `json:"file,omitempty"`
	Heading []ReportFact `json:"heading,omitempty"`
}

// ReportChoices fill :day, :from, :to, :currency, :account and :staff in a query.
type ReportChoices struct {
	Day      *string    `json:"day,omitempty"`
	From     *string    `json:"from,omitempty"`
	To       *string    `json:"to,omitempty"`
	Currency *string    `json:"currency,omitempty"`
	Account  *uuid.UUID `json:"account,omitempty"`
	Staff    *uuid.UUID `json:"staff,omitempty"`
}

type (
	ReportFact   = sheet.Fact
	ReportColumn = sheet.Column
)

type ReportTable struct {
	Columns []ReportColumn `json:"columns"`
	Rows    [][]*string    `json:"rows"`
	Totals  []*string      `json:"totals,omitempty"`
	// Count is how many rows there are, at most RowsInFile or RowsInLarge. More says that
	// there are still others.
	Count int    `json:"count"`
	More  bool   `json:"more"`
	File  []byte `json:"file,omitempty"`
}

// ReportSource is a view that a query can read.
type ReportSource struct {
	Name    string         `json:"name"`
	Columns []ReportColumn `json:"columns"`
}
