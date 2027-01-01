package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"binascore.local/backend/platform/inside"
)

// The agreement that partners read says what the door does.
func TestTheAgreementForPartners(t *testing.T) {
	t.Parallel()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../contracts/partners/partner.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	all := everything
	all.May = append(slices.Clone(all.May), "order")
	p := withTheirs(t, all)
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			code, _ := p.send(method, "/ETSW/live"+strings.NewReplacer("{reference}", "T-1", "{number}", "R-1").Replace(path), "x", nil)
			if want := map[string]int{"GET": 200, "POST": 400}[method]; code != want && path != "/balance" {
				t.Errorf("%s %s: status %d, want %d", method, path, code, want)
			}
		}
	}
	for name, value := range map[string]any{"PartnerAsksName": inside.PartnerAsksName{}, "PartnerHearsName": inside.PartnerHearsName{}, "PartnerArrival": inside.PartnerArrival{}, "PartnerReturn": inside.PartnerReturn{}, "PartnerArrived": inside.PartnerArrived{}, "PartnerBalance": inside.PartnerBalance{}, "Refusal": inside.Refusal{},
		"PartnerAsksPerson": inside.PartnerAsksPerson{}, "PartnerHearsPerson": inside.PartnerHearsPerson{}, "PartnerOrder": inside.PartnerOrder{}, "PartnerOrderState": inside.PartnerOrderState{}} {
		var ours, theirs []string
		for f := range reflect.TypeOf(value).Fields() {
			if n, _, _ := strings.Cut(f.Tag.Get("json"), ","); n != "-" && n != "" && n != "test" { // the address says what is a test
				ours = append(ours, n)
			}
		}
		for n := range doc.Components.Schemas[name].Value.Properties {
			theirs = append(theirs, n)
		}
		slices.Sort(ours)
		slices.Sort(theirs)
		if !slices.Equal(ours, theirs) {
			t.Errorf("%s: %v, the agreement says %v", name, ours, theirs)
		}
	}
}
