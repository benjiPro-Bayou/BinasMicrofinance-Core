package forms

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
)

// node is one element. Its parts stay in the order of the settings, because
// ISO 20022 fixes the order.
type node struct {
	name  string
	attrs []xml.Attr
	text  string
	full  bool // it has a text
	parts []*node
}

var xmlName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.:-]*$`)

// writeXML puts each value at its place. Document/Amt is an element,
// Document/Amt/@Ccy an attribute of it, and Document/@xmlns the name of the form.
func writeXML(pairs []pair) ([]byte, error) {
	top := &node{}
	for _, p := range pairs {
		at := top
		steps := strings.Split(p.place, "/")
		for n, step := range steps {
			name, isAttr := strings.CutPrefix(step, "@")
			if !xmlName.MatchString(name) || isAttr && (n == 0 || n != len(steps)-1) {
				return nil, setting("%s: this is no place", p.place)
			}
			if isAttr {
				at.attrs = append(at.attrs, xml.Attr{Name: xml.Name{Local: name}, Value: p.value})
				continue
			}
			i := slices.IndexFunc(at.parts, func(x *node) bool { return x.name == name })
			if i < 0 {
				at.parts = append(at.parts, &node{name: name})
				i = len(at.parts) - 1
			}
			at = at.parts[i]
			if n == len(steps)-1 {
				if at.full {
					return nil, setting("%s: this place has a value already", p.place)
				}
				at.text, at.full = p.value, true
			}
		}
	}
	if len(top.parts) != 1 {
		return nil, setting("all places of the message begin with the same element")
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	e := xml.NewEncoder(&b)
	if err := top.parts[0].write(e); err != nil {
		return nil, err
	}
	err := e.Close() // writes what is still held back
	return b.Bytes(), err
}

func (n *node) write(e *xml.Encoder) error {
	if n.full && len(n.parts) > 0 {
		return setting("%s: an element has either a value or other elements", n.name)
	}
	start := xml.StartElement{Name: xml.Name{Local: n.name}, Attr: n.attrs}
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	if n.full {
		if err := e.EncodeToken(xml.CharData(n.text)); err != nil {
			return err
		}
	}
	for _, p := range n.parts {
		if err := p.write(e); err != nil {
			return err
		}
	}
	return e.EncodeToken(start.End())
}

// readXML keeps the first value of each place. Names are read without the short
// form in front of them, because every partner chooses its own.
func readXML(body []byte) (func(string) (string, bool), error) {
	d := xml.NewDecoder(bytes.NewReader(body))
	values := map[string]string{}
	first := func(place, value string) {
		if _, there := values[place]; !there {
			values[place] = value
		}
	}
	var path []string
	var text strings.Builder
	roots := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch x := t.(type) {
		case xml.Directive: // no answer needs one, and they can name other files
			return nil, setting("the answer has a part that is not allowed")
		case xml.StartElement:
			if len(path) == 0 {
				roots++
			}
			if len(path) > 50 {
				return nil, setting("the answer is too deep")
			}
			path = append(path, x.Name.Local)
			for _, a := range x.Attr {
				first(strings.Join(path, "/")+"/@"+a.Name.Local, a.Value)
			}
			text.Reset()
		case xml.CharData:
			text.Write(x)
		case xml.EndElement:
			if value := strings.TrimSpace(text.String()); value != "" {
				first(strings.Join(path, "/"), value)
			}
			path = path[:len(path)-1]
			text.Reset()
		}
	}
	if roots != 1 {
		return nil, setting("the answer is no message")
	}
	return func(place string) (string, bool) {
		v, there := values[place]
		return v, there
	}, nil
}
