package organisation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
)

func problem(status int, code, message string) error {
	return httpapi.Problem{Status: status, Code: code, Message: message}
}

var (
	errNotFound = httpapi.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this record does not exist"}
	errChanged  = httpapi.Problem{Status: http.StatusConflict, Code: "changed_meanwhile",
		Message: "somebody else changed this record; read it again and repeat your change"}
)

// The rules that the database itself holds, in words for the form.
var byConstraint = map[string]error{
	"currency_in_use":        httpapi.Wrong("decimals", "currency_in_use", "the decimals and rounding of a currency that was in use stay"),
	"currency_pkey":          errChanged,
	"country_pkey":           errChanged,
	"country_tax_pkey":       errChanged,
	"institution_pkey":       errChanged,
	"level_pkey":             errChanged,
	"office_pkey":            errChanged,
	"employee_pkey":          errChanged,
	"fund_pkey":              errChanged,
	"payment_type_pkey":      errChanged,
	"holiday_pkey":           errChanged,
	"setting_pkey":           errChanged,
	"level_name":             httpapi.Wrong("name", "name_used", "another level has this name"),
	"office_code":            httpapi.Wrong("external_id", "code_used", "another office has or had this code"),
	"office_place_level":     httpapi.Wrong("parent_id", "parent_level", "an office belongs to an open office of a higher level"),
	"office_place_later":     httpapi.Wrong("from", "date_too_early", "an office moves on a later business date"),
	"office_stays":           httpapi.Wrong("level_id", "office_stays", "the level and country of an office stay"),
	"employee_code":          httpapi.Wrong("external_id", "code_used", "another member of staff has this code"),
	"fund_code":              httpapi.Wrong("external_id", "code_used", "another money source has this code"),
	"fund_name":              httpapi.Wrong("name", "name_used", "another money source has this name"),
	"payment_type_code":      httpapi.Wrong("code", "code_used", "another payment type has this code"),
	"payment_type_name":      httpapi.Wrong("name", "name_used", "another payment type has this name"),
	"office_manager_id_fkey": httpapi.Wrong("manager_id", "not_found", "this member of staff does not exist"),
}

// saved writes one record and its audit line with the values before and after.
// read gives nothing for a record that does not exist yet.
func saved[T any](ctx context.Context, tx pgx.Tx, c change.Record, l audit.Line, version int,
	read func() (*T, error), write func() error) (int, error) {

	before, err := read()
	if err != nil {
		return 0, err
	}
	if before == nil && version > 0 {
		return 0, errNotFound
	}
	if err := write(); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && byConstraint[pg.ConstraintName] != nil {
			return 0, byConstraint[pg.ConstraintName]
		}
		if errors.Is(err, store.ErrChanged) {
			return 0, errChanged
		}
		return 0, err
	}
	after, err := read()
	if err != nil {
		return 0, err
	}
	if before != nil {
		l.Old = before
	}
	l.New = after
	return version + 1, audit.Changed(ctx, tx, c, l)
}

// one finds a record in a short list.
func one[T any](list []T, err error, is func(T) bool) (*T, error) {
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(list, is); i >= 0 {
		return &list[i], nil
	}
	return nil, nil
}

func start(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) error {
	if version == 0 && (id.Version() != 7 || id.Variant() != uuid.RFC4122) {
		return httpapi.Wrong("id", "id_form", "a new record needs a UUID of version 7")
	}
	return store.LockStructure(ctx, tx)
}

// texts takes spaces off both ends and refuses an empty or unreadable text.
// The agreement holds the lengths.
func texts(fields map[string]*string) error {
	for field, t := range fields {
		if t == nil {
			continue
		}
		*t = strings.TrimSpace(*t)
		if *t == "" {
			return httpapi.Wrong(field, "field_missing", "this field is empty")
		}
		if strings.ContainsFunc(*t, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }) {
			return httpapi.Wrong(field, "field_wrong", "this text has signs that cannot be read")
		}
	}
	return nil
}

// noEmpty turns an empty text of an optional field into nothing.
func noEmpty(t *string) *string {
	if t == nil || strings.TrimSpace(*t) == "" {
		return nil
	}
	return t
}

// words splits a search text; every word must be found.
func words(search *string) []string {
	if search == nil {
		return []string{}
	}
	return strings.Fields(strings.ToLower(*search))
}

// mostCounted: a list never counts further than this.
const mostCounted = 1001

func limitOf(limit *int) int {
	if limit == nil {
		return 50
	}
	return min(max(*limit, 1), 200)
}

// The cursor is the sort value and the number of the last record of a page.
type cursor struct {
	Sort string    `json:"s"`
	ID   uuid.UUID `json:"i"`
}

func (c cursor) text() *string {
	b, _ := json.Marshal(c)
	t := base64.RawURLEncoding.EncodeToString(b)
	return &t
}

func readCursor(text *string) (string, *uuid.UUID, error) {
	if text == nil {
		return "", nil, nil
	}
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(*text)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || c.ID == uuid.Nil {
		return "", nil, problem(http.StatusBadRequest, "cursor_wrong", "start again at the first page")
	}
	return c.Sort, &c.ID, nil
}

func isTime(t string) bool {
	_, err := time.Parse("15:04", t)
	return err == nil && len(t) == 5
}

func item(list string, i int, field string) string {
	return list + "." + strconv.Itoa(i) + "." + field
}
