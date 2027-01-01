package actiontype

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTheProductHasItsActionTypes(t *testing.T) {
	names := slices.Sorted(maps.Keys(Product().types))
	wanted := []string{
		"calendar.write", "file.write", "mail.send", "payment.approve", "payment.create", "skill.publish",
		"ticket.create", "workflow.start",
	}
	if !slices.Equal(names, wanted) {
		t.Errorf("action types %v, wanted %v", names, wanted)
	}
	for _, name := range names {
		found := kind(t, name)
		// A step token for a write lives three minutes (ADR-0020); no action token may outlive it.
		if found.Name != name || found.Mode != "write" || found.Lifetime <= 0 || found.Lifetime > 3*time.Minute ||
			!strings.Contains("ABC", found.ToolClass) || len(found.ToolClass) != 1 {
			t.Errorf("action type %+v", found)
		}
	}
	if _, ok := Product().Type("mail.delete"); ok {
		t.Error("a type nobody has defined exists")
	}
}

// A misspelt member would keep a text from the detectors or an amount from its limit.
func TestACatalogueThatContradictsItselfIsRefused(t *testing.T) {
	const parameters = `"parameters":{"type":"object","required":["amount","text"],"additionalProperties":false,` +
		`"properties":{"amount":{"type":"integer"},"text":{"type":"string"},"fee":{"type":"integer"},` +
		`"note":{"type":"string"},"to":{"type":"array","items":{"$ref":"#/addresses"}}}}`
	const counted = `"limits":{"test.per-day":1},`
	for name, each := range map[string]struct {
		entry, parameters string
		works             bool
	}{
		"consistent": {
			counted + `"content":["text"],"recipients":["to"],"amount":"amount"`, parameters, true,
		},
		"content that does not exist": {counted + `"content":["txt"]`, parameters, false},
		"recipients nobody can name":  {counted + `"recipients":["cc"]`, parameters, false},
		"an amount that is a text":    {counted + `"amount":"text"`, parameters, false},
		"an amount that can miss":     {counted + `"amount":"fee"`, parameters, false},
		"no limit":                    {`"limits":{}`, parameters, false},
		"a limit that can miss":       {`"limits":{"payments.fees":"fee"}`, parameters, false},
		"a place":                     {counted + `"place":"text"`, parameters, true},
		"a place that can miss":       {counted + `"place":"note"`, parameters, false},
		"a place that is a number":    {counted + `"place":"amount"`, parameters, false},
		"a place that does not exist": {counted + `"place":"folder"`, parameters, false},
		"a derived member nobody has": {counted + `"derived":{"from":"target"}`, parameters, false},
		"derived from the agent":      {counted + `"derived":{"text":"agent"}`, parameters, false},
		"a schema that is none":       {counted + `"content":[]`, `"parameters":{"type":"objekt"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(`{"content":{"addresses":{"type":"string"},"types":{"test.do":{` +
				each.entry + "," + each.parameters + `}}}}`))
			if (err == nil) != each.works {
				t.Errorf("error %v", err)
			}
		})
	}
}

// What is missing here is searched by nobody.
func TestEveryTextOfTheContentIsGivenToTheDetectors(t *testing.T) {
	for _, each := range []struct{ action, declared, texts string }{
		{"mail.send", `{"to":["ada@example.org"],"body":"b","subject":"s"}`, "s|b"},
		{
			"mail.send", `{"to":["ada@example.org"],"subject":"s","body":"b",` +
				`"attachments":[{"passage_or_object":"k09:1","name":"n1"},{"name":"n2","passage_or_object":"k09:2"}]}`,
			"s|b|n1|k09:1|n2|k09:2",
		},
		{
			"workflow.start", `{"definition":"d@1.0.0","note":"n",` +
				`"inputs":{"\ufb01":"last","\ud83d\ude00":"x","b":{"z":"1","a":[2.50,true,null,"y",1e3]}}}`,
			"b|a|2.5|y|1000|z|1|\U0001f600|x|\ufb01|last|n",
		},
		{"payment.approve", `{"payment":"1"}`, ""},
	} {
		declared, err := kind(t, each.action).Normalise([]byte(each.declared), "graph:mailbox/self")
		if err != nil {
			t.Fatal(err)
		}
		if found := strings.Join(declared.Texts(), "|"); found != each.texts {
			t.Errorf("texts of %s are %q, wanted %q", each.action, found, each.texts)
		}
	}
}

func TestWhatAnActionReachesAndCosts(t *testing.T) {
	mail, err := kind(t, "mail.send").Normalise([]byte(
		`{"to":["Grace@Example.org","ada@example.org"],"cc":["grace@example.org"],"subject":"","body":""}`),
		"graph:mailbox/self")
	if err != nil {
		t.Fatal(err)
	}
	if found := mail.Recipients(); !slices.Equal(found, []string{"ada@example.org", "grace@example.org"}) {
		t.Errorf("recipients %v", found)
	}
	costs := map[string]int64{"mail.per-recipient-day": 1, "mail.per-agent-day": 1}
	if found := mail.Quantities(); !maps.Equal(found, costs) || mail.AmountCents() != 0 {
		t.Errorf("quantities %v and an amount of %d", found, mail.AmountCents())
	}
	payment, err := kind(t, "payment.create").Normalise([]byte(
		`{"invoice":"1","amount_cents":120000,"currency":"EUR","creditor":"2"}`), "erp:company-01")
	if err != nil {
		t.Fatal(err)
	}
	costs = map[string]int64{"payments.daily-amount": 120000, "payments.daily-count": 1}
	if found := payment.Quantities(); !maps.Equal(found, costs) || payment.AmountCents() != 120000 {
		t.Errorf("quantities %v and an amount of %d", found, payment.AmountCents())
	}
	if found := payment.Attachments(); found != 0 {
		t.Errorf("%d attachments of a payment", found)
	}
	mail, err = kind(t, "mail.send").Normalise([]byte(`{"to":["ada@example.org"],"subject":"","body":"",`+
		`"attachments":[{"name":"a","passage_or_object":"k09:1"},{"name":"b","passage_or_object":"k09:2"}]}`),
		"graph:mailbox/self")
	if err != nil || mail.Attachments() != 2 {
		t.Errorf("%d attachments of a mail, %v", mail.Attachments(), err)
	}
	if found := payment.Recipients(); len(found) != 0 {
		t.Errorf("recipients of a payment: %v", found)
	}
}
