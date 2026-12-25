package query

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/sheet"
)

// Line lets only a few reports run at the same moment. The others wait a
// little and are then sent away, so reports never take all of the database.
type Line struct {
	places chan struct{}
	wait   time.Duration
}

func NewLine(places int, wait time.Duration) *Line { return &Line{make(chan struct{}, places), wait} }

// most is how large a report may become in memory.
const most = 24 << 20

func (l *Line) Run(ctx context.Context, i *program.Institution, o inside.ReportOrder) (out inside.ReportTable, err error) {
	sql, names, err := Read(o.Query)
	if err != nil {
		return out, err
	}
	args := []any{pgx.QueryExecModeDescribeExec, pgx.QueryResultFormats{pgx.TextFormatCode}}
	for _, name := range names {
		value := map[string]*string{"day": o.Choices.Day, "from": o.Choices.From, "to": o.Choices.To, "currency": o.Choices.Currency}[name]
		if id := map[string]*uuid.UUID{"account": o.Choices.Account, "staff": o.Choices.Staff}[name]; id != nil {
			text := id.String()
			value = &text
		}
		if value == nil {
			return out, wrong("the query uses :" + name + ", but the report does not ask for it")
		}
		args = append(args, *value)
	}
	select {
	case l.places <- struct{}{}:
		defer func() { <-l.places }()
	case <-time.After(l.wait):
		return out, inside.Refusal{Status: http.StatusTooManyRequests, Code: "reports_busy", Message: "many reports run at this moment; try again in a minute"}
	case <-ctx.Done():
		return out, ctx.Err()
	}
	err = inCopy(ctx, i, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('binas.report_key', $1, true)`, o.Key.String()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		return collect(rows, o, &out)
	})
	if err != nil {
		return out, explained(err)
	}
	if o.File != "" {
		if out.More {
			return out, inside.Refusal{Status: http.StatusUnprocessableEntity, Code: "report_too_large", Message: tooMany(o)}
		}
		if out.File, err = sheet.Write(o.File, o.Heading, sheet.Table{Columns: out.Columns, Rows: out.Rows, Totals: out.Totals}); err != nil {
			return out, err
		}
		out.Rows = [][]*string{}
	}
	return out, nil
}

func tooMany(o inside.ReportOrder) string {
	if o.Large {
		return "a file has at most 200,000 rows; choose fewer offices or days"
	}
	return "a file has at most 20,000 rows; choose fewer offices or days, or ask a second person for a large file"
}

// hide leaves only the last four digits of a number that not everybody reads.
func hide(text string) string {
	out, seen := []rune(text), 0
	for n := len(out) - 1; n >= 0; n-- {
		if unicode.IsDigit(out[n]) {
			if seen++; seen > 4 {
				out[n] = '•'
			}
		}
	}
	return string(out)
}

func collect(rows pgx.Rows, o inside.ReportOrder, out *inside.ReportTable) error {
	fields := rows.FieldDescriptions()
	if len(fields) == 0 || len(fields) > 40 {
		return wrong("a report has from 1 to 40 columns")
	}
	sums, summed := make([]decimal.Decimal, len(fields)), make([]bool, len(fields))
	for _, f := range fields {
		kind := typeOf(f.DataTypeOID)
		if kind == "" {
			return wrong("the column " + f.Name + " has a type that a report cannot show; write ::text or ::numeric after it")
		}
		out.Columns = append(out.Columns, inside.ReportColumn{Name: f.Name, Type: kind})
	}
	for _, name := range o.Totals {
		n := slices.IndexFunc(out.Columns, func(c inside.ReportColumn) bool { return c.Name == name })
		if n < 0 || out.Columns[n].Type != "number" && out.Columns[n].Type != "whole" {
			return wrong("there is no column of numbers with the name " + name + ", so it has no total")
		}
		summed[n] = true
	}
	hidden := make([]bool, len(fields))
	for _, name := range o.Hidden {
		n := slices.IndexFunc(out.Columns, func(c inside.ReportColumn) bool { return c.Name == name })
		if n < 0 || summed[n] {
			return wrong("there is no column " + name + " without a total, so its digits cannot be hidden")
		}
		hidden[n], out.Columns[n].Type = true, "text"
	}
	keep, atMost, size := o.Rows, inside.RowsInFile, 0
	if o.File != "" {
		if o.Large {
			atMost = inside.RowsInLarge
		}
		keep = atMost
	}
	out.Rows = [][]*string{}
	for rows.Next() {
		if out.Count == atMost {
			out.More = true
			break
		}
		out.Count++
		line := make([]*string, len(fields))
		for n, raw := range rows.RawValues() {
			if raw == nil {
				continue
			}
			text, err := shown(out.Columns[n].Type, string(raw))
			if err != nil {
				return err
			}
			if hidden[n] {
				text = hide(text)
			}
			size += len(text)
			line[n] = &text
			if summed[n] {
				d, err := decimal.NewFromString(text)
				if err != nil {
					return wrong("the column " + out.Columns[n].Name + " holds " + text + ", which has no total")
				}
				sums[n] = sums[n].Add(d)
			}
		}
		if len(out.Rows) < keep {
			out.Rows = append(out.Rows, line)
		} else {
			size = 0
		}
		if size > most {
			return inside.Refusal{Status: http.StatusUnprocessableEntity, Code: "report_too_large", Message: "this report is too large; choose fewer offices or days"}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// A total of a part would be wrong, so there is none.
	if len(o.Totals) > 0 && !out.More {
		out.Totals = make([]*string, len(fields))
		for n, c := range out.Columns {
			if summed[n] {
				text := plain(c.Type, sums[n])
				out.Totals[n] = &text
			}
		}
	}
	return nil
}

func typeOf(oid uint32) string {
	switch oid {
	case pgtype.TextOID, pgtype.VarcharOID, pgtype.BPCharOID, pgtype.UUIDOID, pgtype.UnknownOID, pgtype.IntervalOID:
		return "text"
	case pgtype.Int2OID, pgtype.Int4OID, pgtype.Int8OID:
		return "whole"
	case pgtype.NumericOID:
		return "number"
	case pgtype.DateOID:
		return "date"
	case pgtype.TimestamptzOID:
		return "time"
	case pgtype.BoolOID:
		return "yes_no"
	}
	return ""
}

// shown turns what the database writes into what the screens and files read.
func shown(kind, text string) (string, error) {
	switch kind {
	case "number":
		d, err := decimal.NewFromString(text)
		if err != nil {
			return text, nil // NaN and Infinity have no other form
		}
		return plain(kind, d), nil
	case "time":
		t, err := time.Parse("2006-01-02 15:04:05.999999Z07", text)
		if err != nil {
			return "", err
		}
		return t.UTC().Format(time.RFC3339), nil
	case "yes_no":
		if text == "t" {
			return "yes", nil
		}
		return "no", nil
	}
	return text, nil
}

// plain writes a number with at least two places, and with more only when
// they say something.
func plain(kind string, d decimal.Decimal) string {
	if kind == "whole" {
		return d.String()
	}
	if r := d.Round(6); r.Equal(r.Truncate(2)) {
		return r.StringFixed(2)
	} else {
		return strings.TrimRight(r.StringFixed(6), "0")
	}
}

// explained turns an error of the database into words for the author. It
// holds no data of clients: the database names only what the query says.
func explained(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch {
	case pg.Code == "57014":
		return inside.Refusal{Status: http.StatusUnprocessableEntity, Code: "too_slow", Message: "this report took more than 2 minutes and was stopped; choose fewer offices or days"}
	case pg.Code == "40001":
		// The copy had to take over a change of the tables that this report read.
		return inside.Refusal{Status: http.StatusTooManyRequests, Code: "copy_changed", Message: "the database changed while this report ran; try again"}
	case pg.Code == "42501":
		return wrong("the query reads something that is not open for reports")
	case strings.HasPrefix(pg.Code, "42"), strings.HasPrefix(pg.Code, "22"), strings.HasPrefix(pg.Code, "0A"), strings.HasPrefix(pg.Code, "21"), pg.Code == "25006":
		return wrong(pg.Message)
	}
	return err
}

// Sources lists the views with their columns.
func Sources(ctx context.Context, pool *pgxpool.Pool) ([]inside.ReportSource, error) {
	conn, err := connect(ctx, pool)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `
		SELECT c.relname, a.attname, a.atttypid FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid
		WHERE c.relnamespace = 'report'::regnamespace AND c.relkind = 'v' AND a.attnum > 0 AND NOT a.attisdropped AND has_table_privilege(c.oid, 'SELECT')
		ORDER BY c.relname, a.attnum`)
	if err != nil {
		return nil, err
	}
	list := []inside.ReportSource{}
	var view, column string
	var kind uint32
	_, err = pgx.ForEachRow(rows, []any{&view, &column, &kind}, func() error {
		if n := len(list); n == 0 || list[n-1].Name != "report."+view {
			list = append(list, inside.ReportSource{Name: "report." + view})
		}
		last := &list[len(list)-1]
		last.Columns = append(last.Columns, inside.ReportColumn{Name: column, Type: typeOf(kind)})
		return nil
	})
	return list, err
}
