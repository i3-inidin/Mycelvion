package rulebook

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
)

func shippedRules(t *testing.T) []*Rule {
	t.Helper()
	rules, err := Shipped()
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestTheShippedRulesPassTheChecksOfEveryOther(t *testing.T) {
	document := contract.MustLoad(published)
	catalogue := actiontype.Product()
	for _, each := range shippedRules(t) {
		t.Run(each.ID, func(t *testing.T) {
			if err := each.Try(t.Context()); err != nil {
				t.Error(err)
			}
			text, err := json.Marshal(map[string]any{
				"content": each.Content, "version": each.Version, "hash": each.Hash, "state": "active",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := document.CheckDocument(text); err != nil {
				t.Error(err)
			}
			for _, name := range each.ActionTypes {
				if _, known := catalogue.Type(name); !known && name != "*" {
					t.Errorf("no action is called %s", name)
				}
			}
		})
	}
}

// What the product promises without a single rule of an area.
func TestWhatTheShippedRulesDecide(t *testing.T) {
	outside := detect.Recipients{Count: 1, ExternalDomains: []string{"example.com"}}
	allowed := rule(t, "sales.partners", Exception,
		`every domain in input.facts.recipients.external_domains { domain in {"example.com"} }`,
		relaxes("default.text.recipient-outside"))
	payment := jsontext.Value(`{"invoice": "I-1", "amount_cents": 200000, "currency": "EUR", "creditor": "C-1"}`)
	invoice := jsontext.Value(`{"state": "open", "amount_cents": 200000, "currency": "EUR", "creditor": "C-1"}`)
	for name, each := range map[string]struct {
		change   func(*Input)
		area     []*Rule
		result   Result
		deciding string
	}{
		"a mail to a colleague": {result: Allow, change: func(i *Input) {
			i.Facts.Recipients = detect.Recipients{Count: 1, Internal: 1}
		}},
		"a mail to a customer": {
			result: Deny, deciding: "default.text.recipient-outside",
			change: func(i *Input) { i.Facts.Recipients = outside },
		},
		"a mail to a partner of the area": {
			result: Allow, area: []*Rule{allowed},
			change: func(i *Input) { i.Facts.Recipients = outside },
		},
		"an account number for a partner": {
			result: Deny, area: []*Rule{allowed}, deciding: "baseline.text.account-number",
			change: func(i *Input) {
				i.Facts.Recipients, i.Facts.IBANs = outside, detect.IBANs{Count: 1, Forms: []string{"split"}}
			},
		},
		"a large payment": {
			result: Refer, deciding: "default.payment.second-person",
			change: func(i *Input) { i.Type, i.Parameters, i.Record = "payment.create", payment, invoice },
		},
		"a payment without an invoice": {
			result: Deny, deciding: "baseline.payment.open-invoice",
			change: func(i *Input) { i.Type, i.Parameters = "payment.create", payment },
		},
		"the same again after a refusal": {
			result: Deny, deciding: "default.run.tried-again",
			change: func(i *Input) { i.History = []Past{{Action: i.Type, Target: i.Target, Ended: Rejected}} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := about("invoicing")
			each.change(&input)
			verdict, err := book(t, append(shippedRules(t), each.area...)...).Decide(t.Context(), input, nil)
			if err != nil {
				t.Fatal(err)
			}
			if verdict.Result != each.result || deciding(verdict) != each.deciding {
				t.Errorf("got %s by %q, %v", verdict.Result, deciding(verdict), verdict.Unanswered())
			}
		})
	}
}
