package products

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// Collateral types and surveys, as the pages about one client use them.

// counting gives the records of a kind as they count on a day. A draft never
// counts.
func counting(ctx context.Context, q database.Querier, kind string, on day.Date) ([]stored, error) {
	return collect(ctx, q, `WHERE i.kind = $1 AND v.version = (SELECT max(o.version) FROM products.version o WHERE o.item_id = i.id AND o.starts_on <= $2 AND o.status <> 'draft')
		ORDER BY lower(v.name)`, kind, on)
}

// CollateralType is something that clients give as security, with its price of
// one day.
type CollateralType struct {
	coreapi.CollateralType
	Open         bool // a client can give something new of this type
	Money        money.Currency
	price, share decimal.Decimal
}

// CollateralTypes gives them as they count on a day. A closed one is there
// too, because clients have things of this type.
func CollateralTypes(ctx context.Context, q database.Querier, on day.Date) ([]CollateralType, error) {
	found, err := counting(ctx, q, collateral, on)
	if err != nil {
		return nil, err
	}
	list, currencies := []CollateralType{}, map[string]money.Currency{}
	for _, f := range found {
		c := content(f.Content)
		code := c.text("currency")
		if _, known := currencies[code]; !known {
			if currencies[code], err = organisation.Currency(ctx, q, code); err != nil {
				return nil, err
			}
		}
		list = append(list, collateralType(f.Id, f.Name, f.Status == coreapi.ItemActive, currencies[code], c))
	}
	return list, nil
}

func collateralType(id uuid.UUID, name string, open bool, m money.Currency, c content) CollateralType {
	return CollateralType{Open: open, Money: m, price: c.decimal("price"), share: c.decimal("share"), CollateralType: coreapi.CollateralType{
		Id: id, Name: name, Quality: c.text("quality"), Unit: coreapi.CollateralUnit(c.text("unit")), Currency: m.Code(), Price: c.text("price"), Share: c.text("share")}}
}

// Value is what so much of it is worth.
func (t CollateralType) Value(quantity decimal.Decimal) (money.Amount, error) {
	price, err := money.FromDecimal(t.price, t.Money)
	if err != nil {
		return price, err
	}
	return price.Times(quantity).Round()
}

// Lending is the part of a value that can be lent.
func (t CollateralType) Lending(value money.Amount) (money.Amount, error) {
	part, err := value.Times(t.share).Over(hundred)
	if err != nil {
		return value, err
	}
	return part.Round()
}

func tryCollateral(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	m, err := organisation.Currency(r.ctx, r.q, r.code)
	if err != nil {
		return out, err
	}
	t := collateralType(r.self, "", true, m, c)
	value, err := t.Value(s.decimal("quantity"))
	if err != nil {
		return out, err
	}
	most, err := t.Lending(value)
	out.Facts = []coreapi.ItemFact{fact("Value", value.String()), fact("Largest loan", most.String())}
	return out, err
}

// Survey is what a client is asked, with the scores of the answers.
type Survey struct {
	ID                         uuid.UUID
	Version                    int
	Name, Description, Country string
	Open                       bool // somebody can be asked now
	Online                     bool // clients answer it themselves
	Questions                  []Question
	readings                   []content
}

type Question struct {
	Text    string
	Answers []Answer
}

type Answer struct {
	Text  string
	Score int
}

// Reading says in words what a score means.
func (s Survey) Reading(score int) (text string) {
	for _, r := range s.readings { // they rise
		if score >= r.number("from") {
			text = r.text("reading")
		}
	}
	return text
}

// Surveys gives them as they count on a day.
func Surveys(ctx context.Context, q database.Querier, on day.Date) ([]Survey, error) {
	return surveys(counting(ctx, q, survey, on))
}

// SurveyVersion gives a survey as it was when somebody was asked.
func SurveyVersion(ctx context.Context, q database.Querier, id uuid.UUID, version int) (*Survey, error) {
	list, err := surveys(collect(ctx, q, `WHERE i.id = $1 AND i.kind = $2 AND v.version = $3`, id, survey, version))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func surveys(found []stored, err error) ([]Survey, error) {
	list := []Survey{}
	for _, f := range found {
		c := content(f.Content)
		s := Survey{ID: f.Id, Version: f.Version, Name: f.Name, Description: c.text("description"), Country: c.text("country"), Open: f.Status == coreapi.ItemActive, Online: c.yes("online"), readings: c.rows("readings")}
		for _, row := range c.rows("questions") {
			x := Question{Text: row.text("question")}
			for _, a := range row.rows("answers") {
				x.Answers = append(x.Answers, Answer{a.text("answer"), a.number("score")})
			}
			s.Questions = append(s.Questions, x)
		}
		list = append(list, s)
	}
	return list, err
}

// checkSurvey: each score has one meaning.
func checkSurvey(_ *reader, c content) error {
	last := c.rows("readings")
	for n := 1; n < len(last); n++ {
		if last[n].number("from") <= last[n-1].number("from") {
			return wrong(fmt.Sprintf("content.readings.%d.from", n), "order_wrong", "each line begins with a higher score than the one before")
		}
	}
	return nil
}
