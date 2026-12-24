// Package query checks the query of a report and runs it. The login can read
// a few views and nothing else, in a transaction that cannot write, so the
// check here is only the first of three walls.
package query

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"binascore.local/backend/platform/inside"
)

func wrong(why string) error {
	return inside.Refusal{Status: http.StatusUnprocessableEntity, Code: "query_wrong", Message: why}
}

// functions are all that a query may call. None of them reads a setting, a
// file or another table, waits, or makes a very large value.
var functions = strings.Fields(`
	sum count min max avg bool_and bool_or string_agg
	row_number rank dense_rank lag lead first_value last_value ntile percent_rank
	abs ceil ceiling floor mod power round sign trunc trim_scale greatest least
	coalesce nullif cast extract
	concat concat_ws left right length lower upper btrim ltrim rtrim trim replace split_part substring position strpos initcap format to_char to_number starts_with
	age date_part date_trunc make_date make_interval to_date now generate_series`)

// notCalls are the words of the language that stand before a bracket.
var notCalls = strings.Fields(`
	and or not in any all some exists between like ilike is as on using when then else case select distinct from where by having limit offset
	union except intersect join lateral over partition filter within group values with materialized order interval numeric decimal varchar char rollup cube sets grouping`)

// refused are words that a query of a report never needs. The database would
// refuse them too.
var refused = strings.Fields(`
	insert update delete merge into create alter drop grant revoke copy call do lock set reset show listen notify truncate execute prepare
	explain analyze vacuum begin commit rollback recursive information_schema tablesample`)

var (
	word   = regexp.MustCompile(`^[A-Za-z_\x{80}-\x{10FFFF}][A-Za-z0-9_$\x{80}-\x{10FFFF}]*`)
	number = regexp.MustCompile(`^[0-9][0-9.]*`)
	blank  = regexp.MustCompile(`^\s+`)
)

// Read checks a query and puts numbered values in place of :day and the
// others. It returns the names in the order of their numbers.
func Read(text string) (sql string, names []string, err error) {
	text = strings.TrimSuffix(strings.TrimSpace(text), ";")
	var out strings.Builder
	first, last, dotted := "", "", false // the first word; the word just before, if any; whether a point stood before it
	for rest := text; rest != ""; {
		take := func(n int) string {
			part := rest[:n]
			rest = rest[n:]
			out.WriteString(part)
			return part
		}
		until := func(end string, from int) error {
			n := strings.Index(rest[from:], end)
			if n < 0 {
				return wrong("something that began does not end: " + rest[:from])
			}
			take(from + n + len(end))
			return nil
		}
		switch {
		case blank.MatchString(rest):
			take(len(blank.FindString(rest)))
			continue
		case strings.HasPrefix(rest, "--"), strings.HasPrefix(rest, "/*"):
			return "", nil, wrong("write no notes in the query; the description is the place for them")
		case rest[0] == '\'' && last == "&":
			return "", nil, wrong("a text after & cannot be used here")
		case rest[0] == '\'':
			if err := until("'", 1); err != nil {
				return "", nil, err
			}
			last = ""
		case rest[0] == '"':
			n := strings.IndexByte(rest[1:], '"')
			if n < 0 {
				return "", nil, wrong("a name in quotes does not end")
			}
			name := strings.ToLower(rest[1 : n+1])
			if last == "&" || strings.HasPrefix(name, "pg_") || name == "information_schema" {
				return "", nil, wrong(name + " cannot be used in a report")
			}
			take(n + 2)
			if strings.HasPrefix(strings.TrimSpace(rest), "(") && last != "as" {
				return "", nil, wrong("a name in quotes cannot be called")
			}
			last = ""
		case strings.HasPrefix(rest, "::"):
			take(2)
			last = "::"
			continue
		case rest[0] == ':' && word.MatchString(rest[1:]):
			name := word.FindString(rest[1:])
			kind := map[string]string{"day": "date", "from": "date", "to": "date", "currency": "text", "account": "uuid", "staff": "uuid"}[name]
			if kind == "" {
				return "", nil, wrong(":" + name + " is not known; there are :day, :from, :to, :currency, :account and :staff")
			}
			at := slices.Index(names, name)
			if at < 0 {
				names, at = append(names, name), len(names)
			}
			out.WriteString("$" + strconv.Itoa(at+1) + "::" + kind)
			rest = rest[1+len(name):]
			last = ""
		case word.MatchString(rest):
			w := take(len(word.FindString(rest)))
			w = strings.ToLower(w)
			if first == "" {
				first = w
			}
			switch {
			case strings.HasPrefix(w, "pg_"), slices.Contains(refused, w) && !dotted, last == "::" && strings.HasPrefix(w, "reg"):
				return "", nil, wrong(w + " cannot be used in a report")
			case strings.HasPrefix(rest, "'"):
				if !slices.Contains([]string{"date", "interval", "timestamp", "timestamptz", "time", "numeric", "in", "like", "then", "else", "when"}, w) {
					return "", nil, wrong(w + "'…' is a form that cannot be used here")
				}
			case strings.HasPrefix(strings.TrimSpace(rest), "("):
				if dotted || !slices.Contains(functions, w) && !slices.Contains(notCalls, w) {
					return "", nil, wrong("the function " + w + " cannot be used in a report")
				}
			}
			last, dotted = w, false
			continue
		case number.MatchString(rest):
			take(len(number.FindString(rest)))
			last = ""
		case strings.ContainsRune(";$\\\x00", rune(rest[0])):
			return "", nil, wrong("write one query, without the sign " + rest[:1])
		default:
			dotted, last = rest[0] == '.', rest[:1]
			take(1)
			continue
		}
		dotted = false
	}
	if first != "select" && first != "with" {
		return "", nil, wrong("a query begins with SELECT or WITH")
	}
	return out.String(), names, nil
}
