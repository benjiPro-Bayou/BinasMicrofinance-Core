// Package sheet reads and writes tables for Excel and as CSV.
package sheet

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

const (
	// LargestExcel is held in memory, because its parts are read in any order.
	LargestExcel = 40 << 20
	// A small file can unpack to an endless one.
	largestPart  = 400 << 20
	largestTexts = 150 << 20
	mostColumns  = 200
	// longestText is a little more than Excel lets a cell hold. A small file
	// could otherwise fill the memory with one cell, or with one long text in
	// each cell of a row.
	longestText  = 40_000
	longestPiece = 4 << 20 // between two marks of XML
)

// ErrForm says in words of the user why a file cannot be read.
type ErrForm string

func (e ErrForm) Error() string { return string(e) }

// Next gives one row after the other, and io.EOF after the last. Empty rows
// come too, so that the number of a row is the one that Excel shows.
type Next func() ([]string, error)

// Open looks at the first bytes to learn what kind of file it is. Excel says
// whether numbers may be the days of Excel.
func Open(content io.Reader) (next Next, excel bool, err error) {
	b := bufio.NewReaderSize(content, 64<<10)
	first, err := b.Peek(4)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	switch {
	case len(first) == 0:
		return nil, false, ErrForm("this file is empty")
	case bytes.HasPrefix(first, []byte("PK\x03\x04")):
		whole, err := io.ReadAll(io.LimitReader(b, LargestExcel+1))
		if err != nil {
			return nil, true, err
		}
		if len(whole) > LargestExcel {
			return nil, true, ErrForm("this Excel file is larger than 40 MB; save it as CSV UTF-8")
		}
		next, err := openExcel(whole)
		return next, true, err
	case bytes.HasPrefix(first, []byte("\xd0\xcf\x11\xe0")):
		return nil, true, ErrForm("this is an old Excel file or one with a password; save it as .xlsx without a password")
	}
	next, err = openCSV(b)
	return next, false, err
}

func openCSV(b *bufio.Reader) (Next, error) {
	if first, _ := b.Peek(3); bytes.Equal(first, []byte("\ufeff")) {
		_, _ = b.Discard(3)
	}
	// Excel writes a semicolon in countries where the comma is in numbers.
	head, _ := b.Peek(32 << 10)
	line, _, _ := bytes.Cut(head, []byte("\n"))
	r := csv.NewReader(b)
	r.FieldsPerRecord, r.ReuseRecord = -1, false
	for _, mark := range []rune{';', '\t'} {
		if bytes.Count(line, []byte(string(mark))) > bytes.Count(line, []byte(string(r.Comma))) {
			r.Comma = mark
		}
	}
	end, empty, held := 0, 0, []string(nil) // the last line of the row before
	return func() ([]string, error) {
		if held == nil {
			got, err := r.Read()
			if err != nil {
				var bad *csv.ParseError
				if errors.As(err, &bad) {
					return nil, ErrForm(fmt.Sprintf("line %d is not written as CSV: %v", bad.Line, bad.Err))
				}
				return nil, err
			}
			if len(got) > mostColumns {
				return nil, ErrForm("this file has too many columns")
			}
			for n, v := range got {
				if !utf8.ValidString(v) {
					return nil, ErrForm("the letters of this file cannot be read; save it as CSV UTF-8")
				}
				// Our own files keep a text from being read as a formula.
				if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) {
					got[n] = v[1:]
				}
			}
			held = got
			// The reader leaves out empty lines, but the number must stay right.
			begin, _ := r.FieldPos(0)
			last, _ := r.FieldPos(len(got) - 1)
			empty = begin - end - 1
			end = last + strings.Count(got[len(got)-1], "\n")
		}
		if empty > 0 {
			empty--
			return []string{}, nil
		}
		out := held
		held = nil
		return out, nil
	}, nil
}

type excel struct {
	files map[string]*zip.File
	texts []string
}

// pieces ends a file that has very much text without a mark of XML in it,
// because the reader of XML keeps such a piece in memory as a whole.
type pieces struct {
	r    io.Reader
	long int
}

func (p *pieces) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if last := bytes.LastIndexByte(b[:n], '<'); last >= 0 {
		p.long = n - last
	} else if p.long += n; p.long > longestPiece {
		return 0, ErrForm("this Excel file is damaged")
	}
	return n, err
}

func (e excel) open(name string) (*xml.Decoder, io.Closer, error) {
	f := e.files[strings.ToLower(name)]
	if f == nil {
		return nil, nil, ErrForm("this is no Excel file")
	}
	r, err := f.Open()
	if err != nil {
		return nil, nil, ErrForm("this Excel file is damaged")
	}
	return xml.NewDecoder(&pieces{r: io.LimitReader(r, largestPart)}), r, nil
}

func (e excel) read(name string, into any) error {
	d, c, err := e.open(name)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := d.Decode(into); err != nil {
		return ErrForm("this Excel file is damaged")
	}
	return nil
}

func openExcel(content []byte) (Next, error) {
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, ErrForm("this Excel file is damaged")
	}
	e := excel{files: map[string]*zip.File{}}
	for _, f := range z.File {
		e.files[strings.ToLower(strings.TrimPrefix(f.Name, "/"))] = f
	}
	var book struct {
		Sheets []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	var links struct {
		List []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := errors.Join(e.read("xl/workbook.xml", &book), e.read("xl/_rels/workbook.xml.rels", &links)); err != nil {
		return nil, ErrForm("this is no Excel file")
	}
	if len(book.Sheets) == 0 {
		return nil, ErrForm("this Excel file has no sheet")
	}
	place := ""
	for _, l := range links.List {
		if l.ID == book.Sheets[0].ID {
			if place = path.Join("xl", l.Target); strings.HasPrefix(l.Target, "/") {
				place = l.Target[1:]
			}
		}
	}
	if e.files["xl/sharedstrings.xml"] != nil {
		if err := e.readTexts(); err != nil {
			return nil, err
		}
	}
	d, _, err := e.open(place)
	if err != nil {
		return nil, err
	}
	return e.rows(d), nil
}

const errLong = ErrForm("a cell of this Excel file has too much text")

// value reads a cell until its end: what it holds, and the text that some
// programs write into the cell itself.
func value(d *xml.Decoder) (plain, inline string, err error) {
	var b strings.Builder
	inside := false
	for {
		t, err := d.Token()
		if err != nil {
			return "", "", err
		}
		switch t := t.(type) {
		case xml.StartElement:
			if inside = t.Name.Local == "v"; t.Name.Local == "is" {
				if inline, err = text(d, "is"); err != nil {
					return "", "", err
				}
			}
		case xml.EndElement:
			if inside = false; t.Name.Local == "c" {
				return b.String(), inline, nil
			}
		case xml.CharData:
			if inside {
				b.Write(t)
			}
			if b.Len() > longestText {
				return "", "", errLong
			}
		}
	}
}

// text puts the pieces of a cell with several styles together. The phonetic
// help of some languages is left out.
func text(d *xml.Decoder, end string) (string, error) {
	var b strings.Builder
	inside, skip := false, 0
	for {
		t, err := d.Token()
		if err != nil {
			return "", err
		}
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name.Local == "rPh" {
				skip++
			}
			inside = t.Name.Local == "t" && skip == 0
		case xml.EndElement:
			inside = false
			if t.Name.Local == "rPh" {
				skip--
			}
			if t.Name.Local == end {
				return b.String(), nil
			}
		case xml.CharData:
			if inside {
				b.Write(t)
			}
			if b.Len() > longestText {
				return "", errLong
			}
		}
	}
}

func (e *excel) readTexts() error {
	d, c, err := e.open("xl/sharedStrings.xml")
	if err != nil {
		return err
	}
	defer c.Close()
	size := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrForm("this Excel file is damaged")
		}
		if s, is := t.(xml.StartElement); is && s.Name.Local == "si" {
			v, err := text(d, "si")
			if errors.Is(err, errLong) {
				return err
			}
			if err != nil {
				return ErrForm("this Excel file is damaged")
			}
			if size += len(v) + 16; size > largestTexts {
				return ErrForm("this Excel file is too large; save it as CSV UTF-8")
			}
			e.texts = append(e.texts, v)
		}
	}
}

func attribute(s xml.StartElement, name string) string {
	for _, a := range s.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// column reads the letters of a cell such as "AB12".
func column(cell string) int {
	n := 0
	for _, r := range cell {
		if r < 'A' || r > 'Z' {
			break
		}
		if n = n*26 + int(r-'A') + 1; n > mostColumns {
			return n
		}
	}
	return n - 1
}

func (e excel) rows(d *xml.Decoder) Next {
	row, empty := 0, 0 // the last row given, and the empty ones still to give
	var held []string
	return func() ([]string, error) {
		for {
			if empty > 0 {
				empty--
				row++
				return []string{}, nil
			}
			if held != nil {
				out := held
				held = nil
				row++
				return out, nil
			}
			t, err := d.Token()
			if errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			if err != nil {
				return nil, ErrForm("this Excel file is damaged")
			}
			if end, is := t.(xml.EndElement); is && end.Name.Local == "sheetData" {
				return nil, io.EOF
			}
			s, is := t.(xml.StartElement)
			if !is || s.Name.Local != "row" {
				continue
			}
			cells, err := e.cells(d)
			if err != nil {
				return nil, err
			}
			if cells == nil {
				cells = []string{}
			}
			held = cells
			if n, err := strconv.Atoi(attribute(s, "r")); err == nil {
				if strings.Join(cells, "") == "" { // formats without content can go down to the last row of all
					held = nil
					continue
				}
				if empty = n - row - 1; empty < 0 || empty > 1<<20 {
					return nil, ErrForm("this Excel file is damaged")
				}
			}
		}
	}
}

func (e excel) cells(d *xml.Decoder) (out []string, _ error) {
	damaged := ErrForm("this Excel file is damaged")
	at := -1
	for {
		t, err := d.Token()
		if err != nil {
			return nil, damaged
		}
		if end, is := t.(xml.EndElement); is && end.Name.Local == "row" {
			return out, nil
		}
		s, is := t.(xml.StartElement)
		if !is || s.Name.Local != "c" {
			continue
		}
		at++
		kind := attribute(s, "t")
		if r := attribute(s, "r"); r != "" {
			at = column(r)
		}
		v, inline, err := value(d)
		if errors.Is(err, errLong) {
			return nil, err
		}
		if err != nil {
			return nil, damaged
		}
		switch kind {
		case "s":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n >= len(e.texts) {
				return nil, damaged
			}
			v = e.texts[n]
		case "inlineStr":
			v = inline
		case "b":
			v = map[string]string{"1": "yes", "0": "no"}[v]
		case "", "n":
			v = number(v)
		}
		if v == "" {
			continue
		}
		if at < 0 || at >= mostColumns {
			return nil, ErrForm("this file has too many columns")
		}
		for len(out) <= at {
			out = append(out, "")
		}
		out[at] = v
	}
}

// number writes a number as Excel shows it. Excel counts with 15 digits, but
// keeps 0.1 + 0.2 as 0.30000000000000004.
func number(v string) string {
	d, err := decimal.NewFromString(v)
	if err != nil || d.Exponent() > 30 || d.Exponent() < -400 {
		return v
	}
	if over := d.NumDigits() - 15; over > 0 {
		d = d.Round(-d.Exponent() - int32(over))
	}
	return d.String()
}
