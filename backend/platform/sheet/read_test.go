package sheet

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func all(t *testing.T, content string) (rows [][]string, err error) {
	t.Helper()
	next, _, err := Open(strings.NewReader(content))
	for err == nil {
		var row []string
		if row, err = next(); err == nil {
			rows = append(rows, row)
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return rows, err
}

func book(t *testing.T, sheet string, more ...string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	files := append([]string{"xl/workbook.xml", `<workbook xmlns="m" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Second in the file" r:id="rId7"/><sheet r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Target="worksheets/other.xml"/><Relationship Id="rId7" Target="/xl/worksheets/sheet3.xml"/></Relationships>`,
		"xl/worksheets/sheet3.xml", `<worksheet><cols/><sheetData>` + sheet + `</sheetData></worksheet>`}, more...)
	for n := 0; n < len(files); n += 2 {
		w, err := z.Create(files[n])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(files[n+1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestReadExcel(t *testing.T) {
	rows, err := all(t, book(t, `<row r="2"><c r="A2" t="s"><v>1</v></c><c r="C2"><v>0.30000000000000004</v></c><c r="D2" t="b"><v>1</v></c></row>
		<row r="4"><c r="A4" t="inlineStr"><is><r><t>Addis </t></r><r><t>Ababa</t></r></is></c><c r="B4"><v>1.5E3</v></c><c r="C4" t="str"><f>A1</f><v>made</v></c></row>
		<row r="1048576"><c r="A1048576" s="4"/></row>`,
		"xl/sharedStrings.xml", `<sst><si><t>none</t></si><si><r><t>ሰላም</t></r><rPh><t>no</t></rPh></si></sst>`))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{}, {"ሰላም", "", "0.3", "yes"}, {}, {"Addis Ababa", "1500", "made"}}
	if !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("%q", rows)
	}
}

func TestReadCSV(t *testing.T) {
	rows, err := all(t, "\ufeffCode;Name\n\n1;\"two\nlines\"\n'-5;x\n")
	if want := [][]string{{"Code", "Name"}, {}, {"1", "two\nlines"}, {"-5", "x"}}; err != nil || !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("%q %v", rows, err)
	}
}

// What the system writes it can also read.
func TestReadOwnFiles(t *testing.T) {
	name, amount := "=Bole", "1234.50"
	for _, kind := range []string{"csv", "excel"} {
		out, err := Write(kind, nil, Table{Columns: []Column{{"Name", "text"}, {"Amount", "number"}}, Rows: [][]*string{{&name, &amount}, {nil, &amount}}})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := all(t, string(out))
		if err != nil || len(rows) != 3 || rows[1][0] != name || !strings.HasPrefix(amount, rows[1][1]) || rows[2][0] != "" {
			t.Errorf("%s: %q %v", kind, rows, err)
		}
	}
}

func TestReadRefuses(t *testing.T) {
	for name, content := range map[string]string{
		"nothing": "", "an old Excel file": "\xd0\xcf\x11\xe0\xa1\xb1", "other letters": "Name\n\xe9t\xe9\n", "a quote without end": "Name\n\"a\n", "a zip that is no book": "PK\x03\x04 no",
		"a text that is not there": book(t, `<row r="1"><c r="A1" t="s"><v>9</v></c></row>`), "a column too far": book(t, `<row r="1"><c r="ZZZ1"><v>9</v></c></row>`),
		"a cell with too much":                    book(t, `<row r="1"><c r="A1"><v>`+strings.Repeat("9", 50_000)+`</v></c></row>`),
		"a text with too much":                    book(t, `<row r="1"><c r="A1" t="inlineStr"><is>`+strings.Repeat("<t>"+strings.Repeat("a", 1000)+"</t>", 50)+`</is></c></row>`),
		"a file that unpacks to a very large one": book(t, `<row r="1"><c r="A1"><v>`+strings.Repeat("9", 6<<20)+`</v></c></row>`),
		"a sheet cut off":                         book(t, `<row r="1"><c r="A1"><v>9`),
	} {
		var form ErrForm
		if _, err := all(t, content); !errors.As(err, &form) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
