package sheet

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"strings"
)

// Fact stands above the table, for example the number of the file.
type Fact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Column has the type text, whole, number, date, time or yes_no.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type Table struct {
	Columns []Column
	Rows    [][]*string
	Totals  []*string
}

// Write puts the heading, with the number of the file and the name of its
// maker, above the table.
func Write(kind string, heading []Fact, t Table) ([]byte, error) {
	switch kind {
	case "csv":
		return asCSV(heading, t)
	case "excel":
		return asExcel(heading, t)
	}
	return nil, fmt.Errorf("no file of the kind %q", kind)
}

// Safe keeps a text from being read as a formula when the file is opened.
func Safe(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}

func asCSV(heading []Fact, t Table) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("\ufeff") // without it, Excel does not read Amharic
	w := csv.NewWriter(&b)
	for _, f := range heading {
		_ = w.Write([]string{Safe(f.Name), Safe(f.Value)})
	}
	if heading != nil {
		_ = w.Write([]string{""})
	}
	line := make([]string, len(t.Columns))
	for n, c := range t.Columns {
		line[n] = Safe(c.Name)
	}
	_ = w.Write(line)
	for _, row := range withTotals(t) {
		for n, v := range row {
			line[n] = ""
			if v != nil {
				line[n] = *v
				if t.Columns[n].Type == "text" || !isNumber(*v) {
					line[n] = Safe(*v)
				}
			}
		}
		_ = w.Write(line)
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func withTotals(t Table) [][]*string {
	if t.Totals == nil {
		return t.Rows
	}
	last := append([]*string{}, t.Totals...)
	if last[0] == nil {
		word := "Total"
		last[0] = &word
	}
	return append(t.Rows[:len(t.Rows):len(t.Rows)], last)
}

func isNumber(text string) bool {
	return text != "" && strings.Trim(text, "-0123456789.") == ""
}

// The other parts of the file never change.
var parts = [][2]string{
	{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
	{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
	// 0 plain, 1 bold, 2 amount, 3 bold amount
	{"xl/styles.xml", `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts count="1"><numFmt numFmtId="164" formatCode="#,##0.00####"/></numFmts><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="4"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/><xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/><xf numFmtId="164" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1" applyNumberFormat="1"/></cellXfs></styleSheet>`},
}

const top = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// Excel keeps 15 digits of a number. A longer one stays exact as a text.
const digitsOfExcel = 15

func asExcel(heading []Fact, t Table) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range parts {
		w, err := z.Create(p[0])
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(top + p[1])); err != nil {
			return nil, err
		}
	}
	w, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	var s bytes.Buffer
	s.WriteString(top + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><cols>`)
	for n, c := range t.Columns {
		width := max(12, len([]rune(c.Name))+2)
		for _, r := range t.Rows[:min(len(t.Rows), 200)] {
			if r[n] != nil {
				width = max(width, min(len([]rune(*r[n]))+4, 50))
			}
		}
		fmt.Fprintf(&s, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, n+1, n+1, width)
	}
	s.WriteString(`</cols><sheetData>`)
	text := func(style int, v string) {
		fmt.Fprintf(&s, `<c t="inlineStr" s="%d"><is><t xml:space="preserve">`, style)
		_ = xml.EscapeText(&s, []byte(v))
		s.WriteString(`</t></is></c>`)
	}
	for _, f := range heading {
		s.WriteString(`<row>`)
		text(1, f.Name)
		text(0, f.Value)
		s.WriteString(`</row>`)
	}
	if heading != nil {
		s.WriteString(`<row/>`)
	}
	s.WriteString(`<row>`)
	for _, c := range t.Columns {
		text(1, c.Name)
	}
	s.WriteString(`</row>`)
	for n, row := range withTotals(t) {
		bold := 0
		if n == len(t.Rows) {
			bold = 1
		}
		s.WriteString(`<row>`)
		for n, v := range row {
			switch kind := t.Columns[n].Type; {
			case v == nil:
				s.WriteString(`<c/>`)
			case (kind == "number" || kind == "whole") && isNumber(*v) && len(strings.Trim(*v, "-")) <= digitsOfExcel:
				style := bold
				if kind == "number" {
					style += 2
				}
				fmt.Fprintf(&s, `<c s="%d"><v>%s</v></c>`, style, *v)
			default:
				text(bold, *v)
			}
		}
		s.WriteString(`</row>`)
	}
	s.WriteString(`</sheetData></worksheet>`)
	if _, err := w.Write(s.Bytes()); err != nil {
		return nil, err
	}
	err = z.Close()
	return b.Bytes(), err
}
