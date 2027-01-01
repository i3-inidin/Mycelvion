package installation

import (
	"strings"
	"testing"
)

// relay is the only tool of these tests.
var relay = []Tool{{ID: "mail-gateway", Adapter: "k11-adapter-smtp"}}

func TestTargetsAreFoundByTheirNames(t *testing.T) {
	own := Target{Name: "smtp:mailbox/self", Tool: "mail-gateway", Kind: "mailbox", DataClass: "internal"}
	shared := Target{
		Name: "smtp:mailbox/invoices", Tool: "mail-gateway", Kind: "mailbox", Area: "finance", DataClass: "internal",
	}
	connected, err := New([]string{"example.org"}, relay, []Target{own, shared})
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []Target{own, shared} {
		if found, known := connected.Target(wanted.Name); !known || found != wanted {
			t.Errorf("%s: %+v, %t", wanted.Name, found, known)
		}
	}
	if !own.Own() || shared.Own() {
		t.Error("only the target that ends with self is the principal's own")
	}
	if _, known := connected.Target("smtp:mailbox/other"); known {
		t.Error("a target that nobody has listed is there")
	}
	if tool, known := connected.Tool("mail-gateway"); !known || tool.Adapter != "k11-adapter-smtp" {
		t.Errorf("tool: %+v, %t", tool, known)
	}
}

func TestWhatDoesNotFitTogetherIsRefused(t *testing.T) {
	invoices := Target{Name: "smtp:mailbox/invoices", Tool: "mail-gateway", Area: "finance"}
	cases := map[string]struct {
		tools   []Tool
		targets []Target
		wanted  string
	}{
		"a tool twice":            {append(relay, relay...), nil, "twice"},
		"a target twice":          {relay, []Target{invoices, invoices}, "twice"},
		"a target without a tool": {nil, []Target{invoices}, "not there"},
		"a target without an area": {
			relay, []Target{{Name: "smtp:mailbox/invoices", Tool: "mail-gateway"}}, "area",
		},
		"a resource that no action can name": {
			relay, []Target{{Name: "files:n", Tool: "mail-gateway", Area: "finance", Resource: "Bu\u0308ro"}}, "NFC",
		},
		"an own target with an area": {
			relay, []Target{{Name: "smtp:mailbox/self", Tool: "mail-gateway", Area: "finance"}}, "area",
		},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := New(nil, each.tools, each.targets); err == nil || !strings.Contains(err.Error(), each.wanted) {
				t.Errorf("%v instead of something about %q", err, each.wanted)
			}
		})
	}
}

func TestOnlyOneToolHasAGuardian(t *testing.T) {
	const name, endpoint = "k20", "https://k20:8444"
	tools := func(second *Guardian) []Tool {
		return []Tool{
			{ID: "calendar", Adapter: "k11-adapter-rest"},
			{ID: "erp-payments", Adapter: "k11-adapter-rest", Guardian: &Guardian{Name: name, Endpoint: endpoint}},
			{ID: "mail-gateway", Adapter: "k11-adapter-smtp", Guardian: second},
		}
	}
	if _, err := New(nil, tools(nil), nil); err != nil {
		t.Errorf("one tool with a guardian: %v", err)
	}
	for what, second := range map[string]*Guardian{
		"the same guardian": {Name: name, Endpoint: endpoint},
		"another name":      {Name: "k20-smtp", Endpoint: endpoint},
		"another endpoint":  {Name: name, Endpoint: "smtp://k20:8465"},
	} {
		_, err := New(nil, tools(second), nil)
		if err == nil || !strings.Contains(err.Error(), "erp-payments and mail-gateway both have a guardian") {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestAutonomyIsOrdered(t *testing.T) {
	cases := []struct {
		allowed, wanted Autonomy
		reaches         bool
	}{
		{Unattended, Supervised, true}, {Supervised, Supervised, true}, {Assist, Supervised, false},
		{"", Assist, false}, {Unattended, "", false}, {"unlimited", Assist, false},
	}
	for _, each := range cases {
		if reaches := each.allowed.Reaches(each.wanted); reaches != each.reaches {
			t.Errorf("%q reaches %q: %t", each.allowed, each.wanted, reaches)
		}
	}
}
