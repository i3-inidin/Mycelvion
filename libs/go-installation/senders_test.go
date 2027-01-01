package installation_test

import (
	"strings"
	"testing"
)

func TestTheConfigurationOfAUnitNamesWhoSendsToIt(t *testing.T) {
	const (
		guardian = `{"unit": "k20-guardian", "workload": "k20", "provides": [], "calls": [],
			"configuration": "k20.configuration.v1", "senders": {"named_in": "senders", "port": 8444}}`
		sender = `{"unit": "k11-adapter-rest", "workload": "k11-adapter-rest", "provides": [], "calls": []}`
		form   = `{"contract": "k20.configuration.v1", "version": "0.1.0", "consumers": ["k20"], "schema": "document",
			"schemas": {"$defs": {"document": {"type": "object"}}}}`
		place = "k20-guardian/tests/configuration.json"
		shown = "  takes requests at port 8444 from the units in senders of its configuration"
	)
	files := map[string]string{
		"k20-guardian": guardian, "k11-adapter-rest": sender,
		"k20-guardian/src/config/generated/k20.configuration.v1.json": form,
	}
	loaded, err := load(t, files)
	if err != nil {
		t.Fatal(err)
	}
	if edges := loaded.Edges(); !strings.Contains(edges, shown+"\n") {
		t.Errorf("without a document the senders are missing in\n%s", edges)
	}
	for document, fault := range map[string]string{
		`{}`:                                                    "the member senders is no list of units",
		`{"senders": "k11-adapter-rest"}`:                       "the member senders is no list of units",
		`{"senders": ["k11-adapter-rest", "k11-adapter-smtp"]}`: "k11-adapter-smtp, which may send to k20-guardian",
	} {
		files[place] = document
		if err := loaded.Configure(directory(t, files)); err == nil || !strings.Contains(err.Error(), fault) {
			t.Errorf("got %v, not %q", err, fault)
		}
	}
	files[place] = `{"senders": ["k11-adapter-rest"]}`
	if err := loaded.Configure(directory(t, files)); err != nil {
		t.Fatal(err)
	}
	if edges := loaded.Edges(); !strings.Contains(edges, shown+": k11-adapter-rest\n") {
		t.Errorf("the senders are missing in\n%s", edges)
	}
	files["k20-guardian"] = strings.Replace(guardian, `"configuration": "k20.configuration.v1", `, "", 1)
	if _, err := load(t, files); err == nil || !strings.Contains(err.Error(), "k20-guardian/unit.json") {
		t.Errorf("senders that no configuration names: %v", err)
	}
}
