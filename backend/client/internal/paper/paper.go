// Package paper makes statements as PDF files that open only with the password
// of the client, and says later whether a file is one of them and unchanged.
package paper

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/day"
)

// Noto Sans with the letters of the Ethiopic script, see FONT-LICENSE.txt.
var (
	//go:embed regular.ttf
	regular []byte
	//go:embed bold.ttf
	bold []byte
	//go:embed words.json
	wordsOf []byte
)

// words are the texts of the app that stand on the page as well.
var words = func() (out map[string]map[string]string) {
	if err := json.Unmarshal(wordsOf, &out); err != nil {
		panic(err)
	}
	return out
}()

// say gives a text in a language, or in English.
func say(language, text string) string {
	if t := words[language][text]; t != "" {
		return t
	}
	return text
}

// kinds are the names of movements, the same as in the app.
var kinds = map[string]string{
	"deposit": "Money in", "withdrawal": "Money out", "transfer": "Transfer", "interest": "Interest", "tax": "Tax", "overdraft": "Interest on the overdraft", "charge": "Fee", "charge_tax": "Tax on a fee",
	"opening": "Balance brought over", "unclaimed": "Moved to unclaimed money", "shares": "Shares", "dividend": "Dividend", "loan": "Loan paid out", "loan_payment": "Loan payment", "money_back": "Money given back", "security_sale": "Sale of a security",
	"loan_payout": "Loan paid out", "loan_part": "Part of the loan paid out", "loan_cancelled": "Loan given back", "loan_applied": "Loan payment", "loan_closing": "Loan paid back early",
	"loan_goodwill": "Relief", "loan_waiver": "Relief", "loan_refund": "Money given back", "loan_undoing": "Correction", "loan_terms": "New terms", "loan_written_off": "Written off", "loan_sold": "Loan sold", "loan_recovery": "Loan payment",
	"loan_brought": "Balance brought over", "loan_stopped": "Correction", "loan_charge": "Fee",
}

// Texts are all texts of the page in English.
func Texts() []string {
	out := []string{"Mini statement", "Name", "Account", "Loan", "From", "Until", "Balance at the start", "Money in", "Money out", "Balance at the end", "Owed at the start", "Borrowed", "Paid back", "Owed at the end",
		"Day", "What", "Amount", "Balance", "No payments in this time.", "Correction", "Taken back later", "Number of this statement", "Made on", "Whoever gets this file can check it at",
		"Receipt", "State", "Reference", "To", "Fee", "Total", "Came back", "Note", "Bill", "Their reference", "Code", "Number of this receipt",
		"For the tax office", "Year", "This year has not ended. The numbers can still change.", "Interest we paid", "Tax taken from it", "Balance on the last day", "Interest you paid", "Still owed on the last day", "Nothing in this year."}
	for _, x := range states {
		out = append(out, x)
	}
	for _, k := range kinds {
		out = append(out, k)
	}
	return out
}

func init() { api.DisableConfigDir() }

// states say what became of a payment. "Being checked" is never "paid".
var states = map[clientapi.PayState]string{clientapi.PayChecking: "Being checked. It is not paid yet.", clientapi.PayDone: "Paid", clientapi.PayReturned: "Not paid. The money came back."}

// Head is what stands above every statement.
type Head struct {
	Institution string
	Color       string // #rrggbb
	Check       string // the address of the page for checks
	Language    string
	Password    string
}

// grouped writes 1234567.50 as 1,234,567.50.
func grouped(amount string) string {
	sign := ""
	if rest, less := strings.CutPrefix(amount, "-"); less {
		sign, amount = "−", rest
	}
	whole, part, there := strings.Cut(amount, ".")
	for n := len(whole) - 3; n > 0; n -= 3 {
		whole = whole[:n] + "," + whole[n:]
	}
	if there {
		whole += "." + part
	}
	return sign + whole
}

// sheet begins a page with the institution and the title on top, and with the
// number and the address for checks below.
func sheet(h Head, title, numbered, number string, made time.Time) *fpdf.Fpdf {
	t := func(text string) string { return say(h.Language, text) }
	const left, width = 15, 180
	f := fpdf.New("P", "mm", "A4", "")
	f.SetMargins(left, 15, left)
	f.SetAutoPageBreak(false, 0)
	f.AddUTF8FontFromBytes("noto", "", regular)
	f.AddUTF8FontFromBytes("noto", "B", bold)
	f.SetCreationDate(made)
	f.SetModificationDate(made)
	f.SetTitle(title+" "+number, true)
	f.SetAuthor(h.Institution, true)
	f.SetLang(h.Language)
	red, green, blue := color(h.Color)
	f.SetFooterFunc(func() {
		f.SetY(-17)
		f.SetFont("noto", "", 8)
		f.SetTextColor(90, 90, 90)
		f.CellFormat(width-20, 4, t(numbered)+": "+number+"  ·  "+t("Made on")+" "+made.Format("2006-01-02 15:04")+" UTC", "", 2, "L", false, 0, "")
		f.CellFormat(width-20, 4, t("Whoever gets this file can check it at")+" "+h.Check, "", 0, "L", false, 0, "")
		f.CellFormat(20, 4, strconv.Itoa(f.PageNo())+" / {pages}", "", 0, "R", false, 0, "")
	})
	f.AliasNbPages("{pages}")
	f.AddPage()
	f.SetFont("noto", "B", 15)
	f.SetTextColor(red, green, blue)
	f.CellFormat(width, 8, h.Institution, "", 2, "L", false, 0, "")
	f.SetFont("noto", "B", 12)
	f.SetTextColor(20, 20, 20)
	f.CellFormat(width, 7, title, "", 1, "L", false, 0, "")
	f.Ln(2)
	return f
}

// Draw makes the page and closes it with the password.
func Draw(h Head, number string, made time.Time, s clientapi.Statement) ([]byte, error) {
	t := func(text string) string { return say(h.Language, text) }
	loan := s.Account.Kind == clientapi.AccountKindLoan
	const width, row = 180, 6
	red, green, blue := color(h.Color)
	f := sheet(h, t("Mini statement"), "Number of this statement", number, made)
	fact := func(name, value string) {
		f.SetFont("noto", "", 9)
		f.SetTextColor(90, 90, 90)
		f.CellFormat(45, 6, t(name), "", 0, "L", false, 0, "")
		f.SetTextColor(20, 20, 20)
		f.CellFormat(width-45, 6, value, "", 1, "L", false, 0, "")
	}
	which, names := "Account", []string{"Balance at the start", "Money in", "Money out", "Balance at the end"}
	if loan {
		which, names = "Loan", []string{"Owed at the start", "Borrowed", "Paid back", "Owed at the end"}
	}
	fact("Name", s.Name)
	fact(which, s.Account.Number+" · "+s.Account.Product)
	fact("From", s.From.String())
	fact("Until", s.Until.String())
	f.Ln(3)
	for n, sum := range []string{s.Start, s.In, s.Out, s.End} {
		weight := ""
		if n == 0 || n == 3 {
			weight = "B"
		}
		f.SetFont("noto", weight, 10)
		f.CellFormat(width-60, row, t(names[n]), "B", 0, "L", false, 0, "")
		f.CellFormat(60, row, s.Account.Currency+" "+grouped(sum), "B", 1, "R", false, 0, "")
	}
	f.Ln(5)
	// The four columns are 24, 90, 33 and 33 wide.
	cell := func(n int, text, border string, fill bool) {
		switch n {
		case 0:
			f.CellFormat(24, row, text, border, 0, "L", fill, 0, "")
		case 1:
			f.CellFormat(90, row, text, border, 0, "L", fill, 0, "")
		default:
			f.CellFormat(33, row, text, border, 0, "R", fill, 0, "")
		}
	}
	fits := func(n int, text string) bool {
		long := f.GetStringWidth(text)
		return long <= 21 || n == 1 && long <= 87 || n > 1 && long <= 30
	}
	head := func() {
		f.SetFillColor(red, green, blue)
		f.SetTextColor(255, 255, 255)
		f.SetFont("noto", "B", 9)
		for n, name := range []string{"Day", "What", "Amount", "Balance"} {
			cell(n, t(name), "", true)
		}
		f.Ln(-1)
		f.SetFont("noto", "", 9)
		f.SetTextColor(20, 20, 20)
	}
	head()
	if len(s.Lines) == 0 {
		f.CellFormat(width, row+2, t("No payments in this time."), "B", 1, "L", false, 0, "")
	}
	for _, l := range s.Lines {
		if f.GetY() > 297-27 {
			f.AddPage()
			head()
		}
		balance := ""
		if l.Balance != nil {
			balance = grouped(*l.Balance)
		}
		for n, text := range []string{l.Date.String(), what(h.Language, l), signed(l.Amount), balance} {
			for !fits(n, text) {
				letters := []rune(strings.TrimSuffix(text, "…"))
				text = string(letters[:len(letters)-1]) + "…"
			}
			cell(n, text, "B", false)
		}
		f.Ln(-1)
	}
	return locked(f, h.Password)
}

// locked closes a page with the password of the client.
func locked(f *fpdf.Fpdf, password string) ([]byte, error) {
	var page, closed bytes.Buffer
	if err := f.Output(&page); err != nil {
		return nil, err
	}
	// The second password opens everything and is known to nobody.
	c := model.NewAESConfiguration(password, rand.Text(), 256)
	c.Permissions = model.PermissionsPrint
	if err := api.Encrypt(context.Background(), bytes.NewReader(page.Bytes()), &closed, c); err != nil {
		return nil, fmt.Errorf("paper: close the file: %w", err)
	}
	return closed.Bytes(), nil
}

func signed(amount string) string {
	if strings.HasPrefix(amount, "-") {
		return grouped(amount)
	}
	return "+" + grouped(amount)
}

func what(language string, l clientapi.Line) string {
	name := kinds[l.Kind]
	if name == "" {
		name = l.Kind
	}
	out := say(language, name)
	if l.Undoes != nil && *l.Undoes {
		out = say(language, "Correction") + ": " + out
	}
	if l.Text != nil && *l.Text != "" {
		out += " · " + *l.Text
	}
	if l.Undone != nil && *l.Undone {
		out += " · " + say(language, "Taken back later")
	}
	return out
}

func color(text string) (red, green, blue int) {
	v, err := strconv.ParseUint(strings.TrimPrefix(text, "#"), 16, 32)
	if err != nil {
		v = 0x1f5fbf
	}
	return int(v >> 16 & 255), int(v >> 8 & 255), int(v & 255)
}

// numberOf makes a number that nobody can guess, without letters that look
// like others.
func numberOf() string {
	const letters = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	b := make([]byte, 14)
	_, _ = rand.Read(b)
	for n := range b {
		b[n] = letters[int(b[n])%len(letters)]
	}
	return "MS" + string(b)
}

// Shown writes a number so that it can be read out.
func Shown(number string) string {
	return number[:4] + "-" + number[4:8] + "-" + number[8:12] + "-" + number[12:]
}

// keep remembers the number and the fingerprint of a file.
func keep(ctx context.Context, pool *pgxpool.Pool, number string, file []byte, from, until day.Date, made time.Time) error {
	print := sha256.Sum256(file)
	_, err := pool.Exec(ctx, `INSERT INTO paper.file (number, print, from_on, until_on, made_at) VALUES ($1, $2, $3, $4, $5)`, number, print[:], from, until, made)
	return err
}

// Make draws a statement and remembers its number and its fingerprint.
func Make(ctx context.Context, pool *pgxpool.Pool, h Head, s clientapi.Statement) (out clientapi.StatementFile, err error) {
	number, made := numberOf(), time.Now().UTC().Truncate(time.Second)
	file, err := Draw(h, Shown(number), made, s)
	if err != nil {
		return out, err
	}
	end := s.Account.Number
	return clientapi.StatementFile{Number: Shown(number), Name: "statement-" + end[max(len(end)-4, 0):] + "-" + s.From.String() + "-" + s.Until.String() + ".pdf", Content: file}, keep(ctx, pool, number, file, s.From, s.Until, made)
}

// MakeYear draws what the tax office asks for: interest, tax and balances.
func MakeYear(ctx context.Context, pool *pgxpool.Pool, h Head, name string, y clientapi.Year) (out clientapi.StatementFile, err error) {
	number, made := numberOf(), time.Now().UTC().Truncate(time.Second)
	t := func(text string) string { return say(h.Language, text) }
	const width = 180
	f := sheet(h, t("For the tax office"), "Number of this statement", Shown(number), made)
	fact := func(name, value, weight string) {
		f.SetFont("noto", "", 9)
		f.SetTextColor(90, 90, 90)
		f.CellFormat(80, 6, t(name), "", 0, "L", false, 0, "")
		f.SetFont("noto", weight, 9)
		f.SetTextColor(20, 20, 20)
		f.CellFormat(width-80, 6, value, "", 1, "L", false, 0, "")
	}
	fact("Name", y.Name, "B")
	fact("Year", name, "B")
	fact("From", y.From.String(), "")
	fact("Until", y.Until.String(), "")
	f.SetFont("noto", "", 9)
	if !y.Over {
		f.CellFormat(width, 6, t("This year has not ended. The numbers can still change."), "", 1, "L", false, 0, "")
	}
	if len(y.Items) == 0 {
		f.Ln(3)
		f.CellFormat(width, 6, t("Nothing in this year."), "", 1, "L", false, 0, "")
	}
	for _, x := range y.Items {
		if f.GetY() > 297-60 {
			f.AddPage()
		}
		f.Ln(4)
		f.SetFont("noto", "B", 10)
		f.CellFormat(width, 7, x.Number+" · "+x.Product, "B", 1, "L", false, 0, "")
		sum := func(name string, amount *string) {
			if amount != nil {
				fact(name, x.Currency+" "+grouped(*amount), "")
			}
		}
		if x.Kind == clientapi.AccountKindLoan {
			sum("Interest you paid", x.Interest)
			sum("Still owed on the last day", &x.Balance)
			continue
		}
		sum("Interest we paid", x.Interest)
		sum("Tax taken from it", x.Tax)
		sum("Balance on the last day", &x.Balance)
	}
	file, err := locked(f, h.Password)
	if err != nil {
		return out, err
	}
	return clientapi.StatementFile{Number: Shown(number), Name: "tax-" + name + ".pdf", Content: file}, keep(ctx, pool, number, file, y.From, y.Until, made)
}

// MakeReceipt draws the receipt of one payment. It opens without a password.
func MakeReceipt(ctx context.Context, pool *pgxpool.Pool, h Head, payer string, p clientapi.Receipt) (out clientapi.StatementFile, err error) {
	number, made := numberOf(), time.Now().UTC().Truncate(time.Second)
	t := func(text string) string { return say(h.Language, text) }
	const left, width = 15, 180
	f := sheet(h, t("Receipt"), "Number of this receipt", Shown(number), made)
	fact := func(name, value string, weight string) {
		if value == "" {
			return
		}
		f.SetFont("noto", "", 10)
		f.SetTextColor(90, 90, 90)
		f.CellFormat(55, 8, t(name), "B", 0, "L", false, 0, "")
		f.SetFont("noto", weight, 10)
		f.SetTextColor(20, 20, 20)
		f.SetX(left + 55)
		f.MultiCell(width-55, 8, value, "B", "L", false)
	}
	sum := func(amount string) string { return p.Currency + " " + grouped(amount) }
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	fact("State", t(states[p.State]), "B")
	fact("Reference", p.Number, "")
	fact("Made on", p.At.UTC().Format("2006-01-02 15:04")+" UTC", "")
	fact("From", payer+" · "+p.AccountNumber, "")
	fact("Name", p.Name, "B")
	fact("To", p.To, "")
	fact("Bill", text(p.Bill), "")
	fact("Amount", sum(p.Amount), "")
	fact("Fee", sum(p.Fee), "")
	fact("Total", sum(p.Total), "B")
	if p.State == clientapi.PayReturned {
		fact("Came back", sum(p.Returned), "B")
	}
	fact("Their reference", text(p.TheirReference), "")
	fact("Code", text(p.Code), "B")
	fact("Note", text(p.Note), "")
	var page bytes.Buffer
	if err := f.Output(&page); err != nil {
		return out, err
	}
	return clientapi.StatementFile{Number: Shown(number), Name: "receipt-" + p.Number + ".pdf", Content: page.Bytes()}, keep(ctx, pool, number, page.Bytes(), p.Date, p.Date, made)
}

// Known is what anybody may hear about a statement.
type Known struct {
	Number      string
	From, Until day.Date
	MadeAt      time.Time
	print       []byte
}

// Is says whether a file is this statement, letter by letter.
func (k Known) Is(file []byte) bool {
	print := sha256.Sum256(file)
	return bytes.Equal(print[:], k.print)
}

// Find gives the statement with a number, or nothing.
func Find(ctx context.Context, pool *pgxpool.Pool, number string) (*Known, error) {
	number = strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(number)))
	k := Known{}
	err := pool.QueryRow(ctx, `SELECT number, from_on, until_on, made_at, print FROM paper.file WHERE number = $1`, number).Scan(&k.Number, &k.From, &k.Until, &k.MadeAt, &k.print)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	k.Number = Shown(number)
	return &k, err
}
