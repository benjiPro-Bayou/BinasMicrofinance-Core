package forms

import (
	"bytes"
	"encoding/csv"
	"errors"
)

// Leaves says whether a service leaves a file with the partner. All others
// only read one that the partner left.
func Leaves(service string) bool {
	return service == "send" || service == "bill" || service == "reverse"
}

// writeFile makes a file with one line of headings and one line of values.
func writeFile(pairs []pair) ([]byte, error) {
	if len(pairs) == 0 {
		return nil, setting("the file would be empty")
	}
	var names, values []string
	for _, p := range pairs {
		names, values = append(names, p.place), append(values, p.value)
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	err := w.WriteAll([][]string{names, values})
	return b.Bytes(), err
}

var errFile = errors.New("forms: a file with one line of headings and one line of values was expected")

func readFile(body []byte) (func(string) (string, bool), error) {
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\ufeff")))).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) != 2 {
		return nil, errFile
	}
	found := map[string]string{}
	for n, name := range rows[0] {
		found[name] = rows[1][n]
	}
	return func(place string) (string, bool) { v, there := found[place]; return v, there }, nil
}
