package watch

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/sheet"
)

// mostNames is how long a list can be. The one of the United Nations has
// about 1,000 names, the longest known ones about 20,000.
const mostNames = 100_000

// file collects the names of a file. Several rows with one number are other
// ways to write one name.
type file struct {
	names   map[string]*coreapi.WatchName // by key
	order   []string
	skipped int
}

func (f *file) add(n coreapi.WatchName) error {
	n.Names = slices.DeleteFunc(n.Names, func(s string) bool { return strings.TrimSpace(s) == "" })
	for i := range n.Names {
		n.Names[i] = short(n.Names[i], 300)
	}
	if !slices.ContainsFunc(n.Names, names.Latin) {
		f.skipped++
		return nil
	}
	key := ""
	if n.Number != nil {
		key = "#" + *n.Number
	} else if key = names.Normal(n.Names[0]); n.Born != nil {
		key += " " + strings.Join(*n.Born, " ")
	}
	old, there := f.names[key]
	if !there {
		if len(f.names) >= mostNames {
			return sheet.ErrForm("this list has more than 100,000 names")
		}
		f.names[key], f.order = &n, append(f.order, key)
		return nil
	}
	for _, name := range n.Names {
		if !slices.Contains(old.Names, name) && len(old.Names) < 200 {
			old.Names = append(old.Names, name)
		}
	}
	old.Born, old.Countries = joined(old.Born, n.Born), joined(old.Countries, n.Countries)
	return nil
}

func joined(a, b *[]string) *[]string {
	if a == nil || b == nil {
		if a == nil {
			return b
		}
		return a
	}
	out := slices.Clone(*a)
	for _, x := range *b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return &out
}

func short(text string, most int) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(text); len(r) > most {
		return string(r[:most])
	}
	return text
}

func some(list ...string) *[]string {
	var out []string
	for _, s := range list {
		if s = short(s, 100); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if out == nil {
		return nil
	}
	return &out
}

func text(s string, most int) *string {
	if s = short(s, most); s == "" {
		return nil
	}
	return &s
}

// read knows two forms: the file of the United Nations, and a table from CSV
// or Excel.
func read(content io.Reader) (*file, error) {
	f := &file{names: map[string]*coreapi.WatchName{}}
	b := bufio.NewReaderSize(content, 64<<10)
	first, err := b.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(first, []byte("\ufeff"))), []byte("<")) {
		err = f.readXML(b)
	} else {
		err = f.readTable(b)
	}
	if err != nil {
		return nil, err
	}
	if len(f.names) == 0 {
		return nil, sheet.ErrForm("this file has no names in Latin letters")
	}
	return f, nil
}

// headings of a table. Each has the words that lists use for it.
var headings = map[string][]string{
	"number":  {"number", "id", "reference", "reference number", "entity id", "no"},
	"name":    {"name", "full name", "whole name", "main name"},
	"others":  {"other names", "aliases", "alias", "also known as", "aka"},
	"kind":    {"kind", "type", "entity type", "subject type"},
	"born":    {"born", "birth date", "date of birth", "birthdate", "dob", "year of birth"},
	"country": {"country", "countries", "nationality", "citizenship"},
	"note":    {"note", "notes", "remark", "remarks", "reason", "position", "public office", "programme"},
}

func parts(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '|' || r == '\n' })
}

func (f *file) readTable(b io.Reader) error {
	next, _, err := sheet.Open(b)
	if err != nil {
		return err
	}
	at := map[string]int{}
	for {
		row, err := next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(at) == 0 {
			for n, cell := range row {
				cell = names.Normal(cell)
				for what, words := range headings {
					if _, has := at[what]; !has && slices.Contains(words, cell) {
						at[what] = n
					}
				}
			}
			if _, has := at["name"]; len(at) > 0 && !has {
				return sheet.ErrForm("the first row needs the headings, at least Name; also known are Number, Other names, Kind, Born, Country and Note")
			}
			continue
		}
		cell := func(what string) string {
			if n, has := at[what]; has && n < len(row) {
				return strings.TrimSpace(row[n])
			}
			return ""
		}
		if cell("name") == "" && cell("others") == "" {
			continue
		}
		n := coreapi.WatchName{Number: text(cell("number"), 60), Names: append([]string{cell("name")}, parts(cell("others"))...), Kind: kindOf(cell("kind")),
			Born: some(days(cell("born"))...), Countries: some(codes(parts(cell("country"))...)...), Note: text(cell("note"), 1000)}
		if err := f.add(n); err != nil {
			return err
		}
	}
}

func kindOf(text string) coreapi.WatchNameKind {
	switch names.Normal(text) {
	case "person", "individual", "p", "human", "natural person":
		return coreapi.WatchedPerson
	case "company", "entity", "e", "organisation", "organization", "enterprise", "group", "legal entity", "vessel":
		return coreapi.WatchedCompany
	}
	return coreapi.WatchedUnknown
}

var (
	isDay  = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	turned = regexp.MustCompile(`\b(\d{1,2})[/.](\d{1,2})[/.](\d{4})\b`)
	isYear = regexp.MustCompile(`\b(1[89]|20)\d{2}\b`)
)

// days finds days and years of birth in a text. Only the year is compared, so
// a day that can be read in two ways does no harm.
func days(s string) (out []string) {
	s = turned.ReplaceAllString(s, "$3")
	for _, part := range parts(s) {
		if d := isDay.FindString(part); d != "" {
			out = append(out, d)
			continue
		}
		if y := isYear.FindAllString(part, 3); y != nil {
			out = append(out, y...)
		}
	}
	return out
}

// regions knows the English names of countries.
var regions = func() map[string]string {
	out := map[string]string{}
	english := display.English.Regions()
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			r, err := language.ParseRegion(string([]rune{a, b}))
			if err == nil && r.IsCountry() && r.String() == string([]rune{a, b}) {
				out[names.Normal(english.Name(r))] = r.String()
			}
		}
	}
	for name, code := range map[string]string{"democratic peoples republic of korea": "KP", "iran islamic republic of": "IR", "syrian arab republic": "SY",
		"russian federation": "RU", "united republic of tanzania": "TZ", "libyan arab jamahiriya": "LY", "united states of america": "US",
		"democratic republic of the congo": "CD", "venezuela bolivarian republic of": "VE", "viet nam": "VN", "united kingdom of great britain and northern ireland": "GB"} {
		out[name] = code
	}
	return out
}()

// codes writes a country as its two letters, and leaves what it does not know.
func codes(list ...string) []string {
	for n, c := range list {
		if c = strings.TrimSpace(c); len(c) == 2 {
			list[n] = strings.ToUpper(c)
		} else if code, known := regions[names.Normal(c)]; known {
			list[n] = code
		}
	}
	return list
}

// listed is a person or a company in the file of the United Nations.
type listed struct {
	Data        string   `xml:"DATAID"`
	Reference   string   `xml:"REFERENCE_NUMBER"`
	First       string   `xml:"FIRST_NAME"`
	Second      string   `xml:"SECOND_NAME"`
	Third       string   `xml:"THIRD_NAME"`
	Fourth      string   `xml:"FOURTH_NAME"`
	Comment     string   `xml:"COMMENTS1"`
	Nationality []string `xml:"NATIONALITY>VALUE"`
	Aliases     []string `xml:"INDIVIDUAL_ALIAS>ALIAS_NAME"`
	Others      []string `xml:"ENTITY_ALIAS>ALIAS_NAME"`
	Countries   []string `xml:"ENTITY_ADDRESS>COUNTRY"`
	Born        []struct {
		Date string `xml:"DATE"`
		Year string `xml:"YEAR"`
		From string `xml:"FROM_YEAR"`
		To   string `xml:"TO_YEAR"`
	} `xml:"INDIVIDUAL_DATE_OF_BIRTH"`
}

func (f *file) readXML(b io.Reader) error {
	wrong := sheet.ErrForm("this XML file is not the list of the United Nations; save the list as a table with the heading Name")
	d := xml.NewDecoder(b)
	d.Strict = true
	first := true
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return wrong
		}
		start, is := t.(xml.StartElement)
		if !is {
			continue
		}
		if first && start.Name.Local != "CONSOLIDATED_LIST" {
			return wrong
		}
		first = false
		if start.Name.Local != "INDIVIDUAL" && start.Name.Local != "ENTITY" {
			continue
		}
		var l listed
		if err := d.DecodeElement(&l, &start); err != nil {
			return wrong
		}
		n := coreapi.WatchName{Kind: coreapi.WatchedCompany, Note: text(l.Comment, 1000), Countries: some(codes(append(l.Nationality, l.Countries...)...)...)}
		if start.Name.Local == "INDIVIDUAL" {
			n.Kind = coreapi.WatchedPerson
		}
		if n.Number = text(l.Reference, 60); n.Number == nil {
			n.Number = text(l.Data, 60)
		}
		n.Names = append([]string{short(strings.Join([]string{l.First, l.Second, l.Third, l.Fourth}, " "), 300)}, append(l.Aliases, l.Others...)...)
		var born []string
		for _, x := range l.Born {
			born = append(born, days(strings.Join([]string{x.Date, x.Year, x.From, x.To}, ";"))...)
		}
		n.Born = some(born...)
		if err := f.add(n); err != nil {
			return err
		}
	}
}
