package imports

import (
	"io"
	"strings"
	"testing"

	"binascore.local/backend/gen/coreapi"
)

// A text that is too long is wrong, and only its beginning is kept.
func TestALongTextIsCut(t *testing.T) {
	rows := [][]string{{"Name"}, {strings.Repeat("ሀ", 13_000)}, {"Bole"}}
	r := reader{columns: []Column{{Name: "Name", Type: coreapi.ImportText}}, most: 10, next: func() ([]string, error) {
		if len(rows) == 0 {
			return nil, io.EOF
		}
		row := rows[0]
		rows = rows[1:]
		return row, nil
	}}
	if err := r.heading(); err != nil {
		t.Fatal(err)
	}
	long, wrong, err := r.row()
	if err != nil || wrong == nil || len(long.values[0]) > longest || !strings.HasPrefix(long.values[0], "ሀሀ") {
		t.Errorf("a long text: %v %v, %d bytes kept", err, wrong, len(long.values[0]))
	}
	if good, wrong, err := r.row(); err != nil || wrong != nil || good.values[0] != "Bole" {
		t.Errorf("the next row: %v %v", err, wrong)
	}
}
