// Package listing holds what every long list has in common: search words, a
// page size, and a cursor that says where the next page starts.
package listing

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"binascore.local/backend/platform/httpapi"
)

// MostCounted: a list never counts further than this.
const MostCounted = 1001

// Words splits a search. Each word must fit.
func Words(search *string) []string {
	if search == nil {
		return []string{}
	}
	return strings.Fields(strings.ToLower(*search))
}

func Limit(limit *int) int {
	if limit == nil {
		return 50
	}
	return min(max(*limit, 1), 200)
}

// Cursor is the sort value and the number of the last record of a page.
type Cursor struct {
	Sort string    `json:"s"`
	ID   uuid.UUID `json:"i"`
}

func (c Cursor) Text() *string {
	b, _ := json.Marshal(c)
	t := base64.RawURLEncoding.EncodeToString(b)
	return &t
}

var ErrCursor = httpapi.Problem{Status: http.StatusBadRequest, Code: "cursor_wrong", Message: "start again at the first page"}

func ReadCursor(text *string) (string, *uuid.UUID, error) {
	if text == nil {
		return "", nil, nil
	}
	var c Cursor
	b, err := base64.RawURLEncoding.DecodeString(*text)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || c.ID == uuid.Nil {
		return "", nil, ErrCursor
	}
	return c.Sort, &c.ID, nil
}
