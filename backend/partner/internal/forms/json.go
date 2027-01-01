package forms

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

// writeJSON puts each value at its place, such as payment.amount or items.0.id.
// Values stay texts, so no amount becomes an inexact number on the way.
func writeJSON(pairs []pair) ([]byte, error) {
	var root any
	for _, p := range pairs {
		var err error
		if root, err = put(root, strings.Split(p.place, "."), p); err != nil {
			return nil, err
		}
	}
	if root == nil {
		root = map[string]any{}
	}
	return json.Marshal(root)
}

func put(at any, steps []string, p pair) (any, error) {
	if len(steps) == 0 {
		if at != nil {
			return nil, setting("%s: this place has a value already", p.place)
		}
		return p.value, nil
	}
	if steps[0] == "" {
		return nil, setting("%s: this is no place", p.place)
	}
	if n, err := strconv.Atoi(steps[0]); err == nil {
		list, ok := at.([]any)
		if at != nil && !ok {
			return nil, setting("%s: this place is no list", p.place)
		}
		if n < 0 || n > len(list) {
			return nil, setting("%s: the lines of a list begin with 0 and leave none out", p.place)
		}
		if n == len(list) {
			list = append(list, nil)
		}
		list[n], err = put(list[n], steps[1:], p)
		return list, err
	}
	object, ok := at.(map[string]any)
	if at != nil && !ok {
		return nil, setting("%s: this place has a value already", p.place)
	}
	if object == nil {
		object = map[string]any{}
	}
	var err error
	object[steps[0]], err = put(object[steps[0]], steps[1:], p)
	return object, err
}

func readJSON(body []byte) (func(string) (string, bool), error) {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber() // amounts stay as they were written
	var root any
	if err := d.Decode(&root); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, setting("there is more after the answer")
	}
	return func(place string) (string, bool) {
		at := root
		for step := range strings.SplitSeq(place, ".") {
			switch x := at.(type) {
			case map[string]any:
				at = x[step]
			case []any:
				n, err := strconv.Atoi(step)
				if err != nil || n < 0 || n >= len(x) {
					return "", false
				}
				at = x[n]
			default:
				return "", false
			}
		}
		switch x := at.(type) {
		case string:
			return x, true
		case json.Number:
			return x.String(), true
		case bool:
			return strconv.FormatBool(x), true
		}
		return "", false
	}, nil
}
