package loans

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

var errNoOffer = problem("no_offer", "there are no facts for this client before the loan is approved")

// Facts gives the facts sheet of one client. Once the client has answered it
// is the sheet that the client saw.
func Facts(ctx context.Context, q database.Querier, k *personal.Keys, id, client uuid.UUID, language *string) (out coreapi.LoanFacts, err error) {
	a, err := seen(ctx, q, id)
	if err != nil {
		return out, err
	}
	n := slices.IndexFunc(a.parts, func(p part) bool { return p.client == client })
	if n < 0 {
		return out, record.NotFound
	}
	p := a.parts[n]
	if p.facts != nil {
		out = *p.facts
		out.Version, out.Answer, out.AnsweredOn = a.version, p.answer, p.answeredOn
		return out, nil
	}
	if p.contract == nil {
		return out, errNoOffer
	}
	wanted := ""
	if language != nil {
		wanted = *language
	}
	return sheet(ctx, q, k, a, p, wanted)
}

// sheet writes the facts in a language, or in English when nobody has written
// the words in that language yet.
func sheet(ctx context.Context, q database.Querier, k *personal.Keys, a *application, p part, language string) (out coreapi.LoanFacts, err error) {
	languages, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	full, err := clients.Get(reach.Without(ctx), q, k, today, p.client)
	if err != nil {
		return out, err
	}
	known := func(code string) bool {
		return slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == code })
	}
	if language == "" {
		if language = main; full.Details.Language != nil && known(*full.Details.Language) {
			language = *full.Details.Language
		}
	} else if !known(language) {
		return out, httpapi.Wrong("language", "language_unknown", "add this language to a country first")
	}
	written, err := products.FactsWords(ctx, q, *a.approvedOn)
	if err != nil {
		return out, err
	}
	words, there := written[language]
	if !there {
		words = written["en"]
	}
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return out, err
	}
	rules, err := Rules(ctx, q)
	if err != nil {
		return out, err
	}
	terms, err := products.Explain(*p.contract, *p.from)
	if err != nil {
		return out, err
	}
	out = coreapi.LoanFacts{Version: a.version, Institution: home.Name, Title: words["title"], Client: coreapi.Named{Id: p.client, Name: full.Client.Name}, Number: a.number, Language: language, InLanguage: there,
		Languages: []coreapi.LoanFactsLanguage{}, On: *a.approvedOn, Until: *a.offerUntil, Terms: terms, Words: words}
	for _, l := range languages {
		_, has := written[l.Code]
		out.Languages = append(out.Languages, coreapi.LoanFactsLanguage{Code: l.Code, Name: l.OwnName, There: has})
	}
	olds, err := replaced(ctx, q, a.replaces)
	if err != nil {
		return out, err
	}
	if olds = slices.DeleteFunc(olds, func(l *loan) bool { return l.client != p.client || l.status != coreapi.LoanRuns }); len(olds) > 0 {
		if out.PaysBack, err = oldLoans(ctx, q, olds, today); err != nil {
			return out, err
		}
	}
	sum := func(text string) string { return a.currency + " " + text }
	places := p.contract.Terms.Loan.Decimals
	fees := decimal.Zero
	for _, t := range []string{terms.Fees, terms.Tax} {
		v, err := decimal.NewFromString(t)
		if err != nil {
			return out, err
		}
		fees = fees.Add(v)
	}
	line := func(list *[]coreapi.LoanFactsLine, word, says string) {
		*list = append(*list, coreapi.LoanFactsLine{Name: words[word], Says: says})
	}
	out.Cost, out.GoodToKnow = []coreapi.LoanFactsLine{}, []coreapi.LoanFactsLine{}
	for _, x := range [][2]string{{"loan", sum(p.approved.StringFixed(places))}, {"get", sum(terms.Payout)}, {"at_start", sum(terms.Apart)}, {"interest", sum(terms.Interest)}, {"fees", sum(fees.StringFixed(places))},
		{"cost", sum(terms.Cost)}, {"back", sum(terms.Repaid)}, {"rate", terms.Rate}, {"true_rate", terms.TrueRate}, {"payments", fmt.Sprint(len(terms.Installments))}} {
		line(&out.Cost, x[0], x[1])
	}
	if last := len(terms.Installments) - 1; last >= 0 {
		least, most := terms.Installments[0].Payment, terms.Installments[0].Payment
		for _, i := range terms.Installments {
			if decimal.RequireFromString(i.Payment).LessThan(decimal.RequireFromString(least)) {
				least = i.Payment
			}
			if decimal.RequireFromString(i.Payment).GreaterThan(decimal.RequireFromString(most)) {
				most = i.Payment
			}
		}
		each := sum(most)
		if least != most {
			each = fill(words["from_to"], "least", sum(least), "most", sum(most))
		}
		line(&out.Cost, "payment", each)
		line(&out.Cost, "first", terms.Installments[0].Due.String())
		line(&out.Cost, "last", terms.Installments[last].Due.String())
	}
	line(&out.GoodToKnow, "late", late(words, p.contract.Penalty, sum))
	line(&out.GoodToKnow, "early", early(words, p.contract.Early, sum))
	back := words["back_out_no"]
	if rules.CoolingOffDays > 0 {
		back = fill(words["back_out_days"], "days", fmt.Sprint(rules.CoolingOffDays))
	}
	line(&out.GoodToKnow, "back_out", back)
	ids := []uuid.UUID{}
	for _, g := range a.guarantors {
		ids = append(ids, g.client)
	}
	names, err := clients.Names(ctx, q, ids)
	if err != nil {
		return out, err
	}
	var guarantors, securities []string
	for _, g := range a.guarantors {
		if g.answer == coreapi.GuarantorYes {
			guarantors = append(guarantors, names[g.client]+", "+sum(g.amount.StringFixed(places)))
		}
	}
	for _, s := range a.security {
		securities = append(securities, s.name+", "+sum(s.amount.StringFixed(places)))
	}
	for _, x := range []struct {
		word string
		list []string
	}{{"guarantors", guarantors}, {"security", securities}, {"other_fees", terms.Later}} {
		says := words["none"]
		if len(x.list) > 0 {
			says = strings.Join(x.list, "; ")
		}
		line(&out.GoodToKnow, x.word, says)
	}
	return out, nil
}

// fill puts figures into words.
func fill(words string, pairs ...string) string {
	for n := 0; n < len(pairs); n += 2 {
		words = strings.ReplaceAll(words, "{"+pairs[n]+"}", pairs[n+1])
	}
	return words
}

func late(words map[string]string, p calculation.Penalty, sum func(string) string) string {
	var out []string
	days := fmt.Sprint(p.After)
	if p.Rate.IsPositive() {
		out = append(out, fill(words["late_rate"], "percent", p.Rate.String(), "days", days))
	}
	if p.Percent.IsPositive() {
		out = append(out, fill(words["late_once"], "percent", p.Percent.String(), "days", days))
	}
	if p.Amount.IsPositive() {
		out = append(out, fill(words["late_amount"], "amount", sum(p.Amount.String()), "days", days))
	}
	if len(out) == 0 {
		return words["late_free"]
	}
	return strings.Join(out, "; ")
}

func early(words map[string]string, e calculation.EarlyEnd, sum func(string) string) string {
	var out []string
	if e.AllInterest {
		out = append(out, words["early_interest"])
	}
	if e.Percent.IsPositive() {
		out = append(out, fill(words["early_fee"], "percent", e.Percent.String()))
	}
	if e.Amount.IsPositive() {
		out = append(out, sum(e.Amount.String()))
	}
	if len(out) == 0 {
		return words["early_free"]
	}
	return strings.Join(out, "; ")
}

// Answer keeps what a client said to the facts sheet, with the sheet. When
// everybody has answered the application is ready, or over when nobody wants
// the loan. A yes can still become a no until the money is paid out.
func Answer(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id, client uuid.UUID, in coreapi.LoanFactsReply) (int, error) {
	before, err := held(ctx, tx, id, in.Version)
	if err != nil {
		return 0, err
	}
	if !before.decided() {
		return 0, errNoOffer
	}
	a := *before
	a.parts = slices.Clone(before.parts)
	n := slices.IndexFunc(a.parts, func(p part) bool { return p.client == client })
	if n < 0 {
		return 0, record.NotFound
	}
	p := &a.parts[n]
	yes := in.Answer == coreapi.SaidYes
	done, err := paidParts(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if _, paid := done[client]; paid {
		return 0, problem("loan_paid_out", "this loan is paid out already; in the first days the client can give it back")
	}
	if p.answer != nil && (yes || *p.answer == coreapi.SaidNo) {
		return 0, problem("answered_already", "this client has answered; after a no the loan needs a new decision")
	}
	if yes && a.offerUntil.Before(r.BusinessDate) {
		return 0, problem("offer_over", "the client could accept until "+a.offerUntil.String()+"; the loan needs a new decision")
	}
	if yes && len(in.Files) == 0 {
		return 0, httpapi.Wrong("files", "paper_missing", "add the signed facts sheet")
	}
	facts, err := sheet(ctx, tx, k, &a, *p, in.Language)
	if err != nil {
		return 0, err
	}
	if yes && !facts.InLanguage && !in.ReadOut {
		return 0, httpapi.Wrong("read_out", "read_out_needed", "there are no words in this language yet, so somebody must read the sheet out in it")
	}
	if err := files.Attach(ctx, tx, r, "files", Record, id, in.Files); err != nil {
		return 0, err
	}
	p.answer, p.answeredOn, p.language, p.readOut, p.facts = &in.Answer, &r.BusinessDate, &in.Language, &in.ReadOut, &facts
	p.files = append(slices.Clone(p.files), in.Files...)
	waits := slices.ContainsFunc(a.parts, func(p part) bool { return p.answer == nil })
	wanted := slices.ContainsFunc(a.parts, func(p part) bool {
		_, paid := done[p.client]
		return !paid && p.answer != nil && *p.answer == coreapi.SaidYes
	})
	var reason *string
	switch {
	case waits || wanted && a.stage == coreapi.StageReady:
		return a.save(ctx, tx, r, before, nil)
	case wanted:
		a.stage = coreapi.StageReady
	case len(done) > 0:
		a.stage = coreapi.StagePaid
	default:
		a.stage, reason = coreapi.StageWithdrawn, ptr("The client did not accept the loan")
		a.reason = reason
	}
	a.stageOn = r.BusinessDate
	return a.save(ctx, tx, r, before, reason)
}
