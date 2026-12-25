package products

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// factsWords are the words of the facts sheet of a loan. The program has them
// in English; for another language somebody writes them down as a setting. What
// stands in { } is a figure and must stay.
var factsWords = [][2]string{
	{"title", "Your loan facts"}, {"client", "Client"}, {"loan", "Loan"}, {"get", "You get"}, {"at_start", "You pay at the start"}, {"fees", "Fees and taxes"}, {"interest", "Interest in all"},
	{"back", "You pay back"}, {"cost", "What the loan costs you"}, {"rate", "Interest rate, % a year"}, {"true_rate", "Yearly cost with the fees (APR), %"},
	{"payments", "Payments"}, {"first", "First payment"}, {"last", "Last payment"}, {"payment", "Each payment"}, {"from_to", "from {least} to {most}"},
	{"good_to_know", "Good to know"}, {"late", "If you pay late"}, {"late_rate", "{percent}% a year on the late amount, after {days} days"}, {"late_once", "{percent}% of the late payment, after {days} days"},
	{"late_amount", "{amount} for each late payment, after {days} days"}, {"late_free", "No extra cost"},
	{"early", "If you close the loan early"}, {"early_free", "No extra cost"}, {"early_fee", "{percent}% of what is not due yet"}, {"early_interest", "You still pay the whole interest"},
	{"back_out", "If you change your mind"}, {"back_out_days", "{days} days to give the money back"}, {"back_out_no", "Before the money is paid out"},
	{"guarantors", "Guarantors"}, {"security", "Security"}, {"none", "None"}, {"other_fees", "Fees that can come later"}, {"accept_until", "You can accept until"},
	{"schedule", "All payments"}, {"date", "Date"}, {"principal", "Principal"}, {"left", "Left"}, {"interest_part", "Interest"}, {"payment_part", "Payment"},
	{"i_read", "I read the facts, or somebody read them to me in my language."}, {"signature", "Signature of the client"}, {"witness", "Signature of who read them out"},
}

var figures = regexp.MustCompile(`\{[a-z]+\}`)

func factsKind() kind {
	fields := []field{text("language", "Language, as the code of the country settings", 3, must)}
	for _, w := range factsWords {
		fields = append(fields, text(w[0], w[1], 160, must))
	}
	return kind{ItemDescription: coreapi.ItemDescription{Kind: loanFacts, Group: GroupForm, Name: "Words of the loan facts sheet", Plural: "Words of the loan facts sheet", Columns: []string{"language", "title"},
		Note:     ptr("One record for each language. English is there already. What stands in { } is a figure of the loan and must stay as it is. Somebody who speaks the language well must check the words."),
		Sections: []coreapi.ItemSection{section("Words", fields...)}},
		check: func(r *reader, c content) error {
			languages, _, _, err := organisation.Languages(r.ctx, r.q)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == c.text("language") }) {
				return wrong("content.language", "language_unknown", "add this language to a country first")
			}
			for _, w := range factsWords {
				has, wants := figures.FindAllString(c.text(w[0]), -1), figures.FindAllString(w[1], -1)
				slices.Sort(has)
				slices.Sort(wants)
				if !slices.Equal(has, wants) {
					return wrong("content."+w[0], "figures_wrong", "this must have "+strings.Join(append(wants, "no other { }"), " and "))
				}
			}
			return nil
		}}
}

// FactsWords gives the words of the facts sheet by language. English is
// always there.
func FactsWords(ctx context.Context, q database.Querier, on day.Date) (map[string]map[string]string, error) {
	out := map[string]map[string]string{"en": {}}
	for _, w := range factsWords {
		out["en"][w[0]] = w[1]
	}
	found, err := counting(ctx, q, loanFacts, on)
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		c := content(f.Content)
		if f.Status != coreapi.ItemActive {
			continue
		}
		words := map[string]string{}
		for _, w := range factsWords {
			words[w[0]] = c.text(w[0])
		}
		out[c.text("language")] = words
	}
	return out, nil
}
