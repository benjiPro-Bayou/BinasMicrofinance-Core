package file

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"binascore.local/backend/platform/inside"
)

func p(text string) *string { return &text }

func TestFiles(t *testing.T) {
	table := inside.ReportTable{Columns: []inside.ReportColumn{{Name: "Name", Type: "text"}, {Name: "=Sum", Type: "number"}},
		Rows:   [][]*string{{p("=HYPERLINK(1)"), p("-1234.50")}, {p("ሰላም <&>"), nil}, {p("long"), p("12345678901234567.89")}},
		Totals: []*string{nil, p("12345678901233333.39")}, Count: 3}
	heading := []inside.ReportFact{{Name: "Number", Value: "RP-1"}, {Name: "Made by", Value: "@abel"}}

	out, err := Write("csv", heading, table)
	if err != nil {
		t.Fatal(err)
	}
	want := "\ufeffNumber,RP-1\nMade by,'@abel\n\nName,'=Sum\n'=HYPERLINK(1),-1234.50\nሰላም <&>,\nlong,12345678901234567.89\nTotal,12345678901233333.39\n"
	if string(out) != want {
		t.Errorf("csv: %q\nwant %q", out, want)
	}

	if out, err = Write("excel", heading, table); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	sheet := ""
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(r)
		if d := xml.NewDecoder(bytes.NewReader(text)); true {
			for {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: %v", f.Name, err)
				}
			}
		}
		if strings.HasSuffix(f.Name, "sheet1.xml") {
			sheet = string(text)
		}
	}
	for _, part := range []string{`<c s="2"><v>-1234.50</v></c>`, `>=HYPERLINK(1)</t>`, `ሰላም &lt;&amp;&gt;`, `>12345678901234567.89</t>`, `RP-1`, `>Total</t>`} {
		if !strings.Contains(sheet, part) {
			t.Errorf("the sheet has no %s", part)
		}
	}
	if strings.Contains(sheet, "<f>") {
		t.Error("the sheet holds a formula")
	}
	if _, err := Write("pdf", nil, table); err == nil {
		t.Error("an unknown form was taken")
	}
}
