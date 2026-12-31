package facts

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// installation returns what the sources say about an installation with two providers.
func installation() Sheet {
	month, no := 30, false
	return Sheet{
		DataClasses: []DataClass{{"public", "For all"}, {"internal", "For us"}, {"restricted", "For few"}},
		Purposes: []Record{
			{Purpose: "answer-question", Description: "Answer a question", LegalBasis: "gdpr-6-1-f",
				DataClasses: []string{"internal", "public"}, AgentsAllowed: true, RetentionDays: &month},
			{Purpose: "audit", Description: "Look after things", LegalBasis: "gdpr-6-1-c",
				DataClasses: []string{"restricted"}},
		},
		Providers: []Provider{
			{ID: "own", Family: "openai-compatible", Location: "local", Models: []Model{
				{ID: "own/small", State: "measuring", Capabilities: []string{"text"},
					DataClasses: []string{"restricted", "public"}},
			}},
			{ID: "far", Family: "gemini", Location: "eu", NoTraining: &no, RetentionDays: &month, Models: []Model{
				{ID: "far/b", State: "available", Capabilities: []string{"vision", "text"},
					DataClasses: []string{"public"}},
				{ID: "far/a", State: "available", Capabilities: []string{"embed"},
					DataClasses: []string{"internal"}},
			}},
		},
		Holders: []Place{{"k05", "Conversations", "All are deleted"}},
	}
}

func TestASheetSaysWhoCanGetWhat(t *testing.T) {
	made := Make(installation())
	far, own := made.Providers[0], made.Providers[1]
	if far.ID != "far" || !slices.Equal(far.DataClasses, []string{"public", "internal"}) {
		t.Errorf("far may receive %+v", far)
	}
	if !slices.Equal(own.DataClasses, []string{"public", "restricted"}) {
		t.Errorf("own may receive %+v", own)
	}
	expected := [][]Recipient{{{"far", "eu"}, {"own", "local"}}, {{"own", "local"}}}
	for index, each := range made.Purposes {
		if !slices.Equal(each.Recipients, expected[index]) {
			t.Errorf("recipients for %s: %+v", each.Purpose, each.Recipients)
		}
	}
}

// Another order in the catalogues is no other sheet, and what has changed is one.
func TestTheContentDependsOnTheConfigurationOnly(t *testing.T) {
	content := func(from Sheet) string {
		t.Helper()
		text, err := Make(from).Content()
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	turned, changed := installation(), installation()
	slices.Reverse(turned.Providers)
	slices.Reverse(turned.Providers[0].Models)
	slices.Reverse(turned.Purposes[0].DataClasses)
	if content(turned) != content(installation()) {
		t.Error("the order of the sources changes the sheet")
	}
	changed.Providers[0].Models[0].State = "available"
	if content(changed) == content(installation()) {
		t.Error("a change is not in the sheet")
	}
}

// A data class that the catalogue does not know stays visible, and what the sources have is not touched.
func TestNothingGetsLost(t *testing.T) {
	from := installation()
	from.Providers[1].Models[0].DataClasses = []string{"unheard-of", "restricted", "restricted", "public"}
	before := installation()
	before.Providers[1].Models[0].DataClasses = slices.Clone(from.Providers[1].Models[0].DataClasses)
	found, expected := Make(from).Providers[0].DataClasses, []string{"public", "internal", "restricted", "unheard-of"}
	if !slices.Equal(found, expected) {
		t.Errorf("data classes %q", found)
	}
	if !reflect.DeepEqual(from, before) {
		t.Error("making a sheet has changed its source")
	}
}

func TestTheTextNamesWhatIsNotStated(t *testing.T) {
	sheet := Published{Hash: wire.SHA256([]byte("sheet")), Sheet: Make(installation())}
	text := string(sheet.Markdown())
	for _, wanted := range []string{
		"## What the system is for\n\n- The platform answers",
		"- **answer-question**: Answer a question. For people and agents. Data: public, internal. " +
			"Legal basis: gdpr-6-1-f. The data is kept for 30 days.",
		"For only people. Data: restricted. Legal basis: gdpr-6-1-c. The data is kept for a time that is not stated.",
		"- **far** (gemini), in the European Union. The contract does not exclude training with the data. " +
			"The provider keeps the data for 30 days.\n  - far/a: embed. Data: internal.\n  - far/b: text, vision.",
		"- **own** (openai-compatible), part of this installation. Whether the provider trains with the data " +
			"is not stated. The provider keeps the data for a time that is not stated.",
		"own/small: text. Data: public, restricted. Its quality has not been measured yet.",
		"- **k05**: Conversations. Erasure: All are deleted.",
		"has not named anybody yet",
	} {
		if !strings.Contains(text, wanted) {
			t.Errorf("the text does not say %q:\n%s", wanted, text)
		}
	}
	sheet.Contact, sheet.Providers = "Ask Dora", nil
	text = string(sheet.Markdown())
	if !strings.Contains(text, "No provider of models is set up.") || !strings.HasSuffix(text, "\n\nAsk Dora\n") {
		t.Errorf("without providers and with a contact:\n%s", text)
	}
}

// Statements are translated by their ID, so each has one of its own.
func TestStatementsHaveAnIDOfTheirOwn(t *testing.T) {
	known := map[string]bool{}
	for _, each := range statements {
		if known[each.ID] || each.Text == "" || !strings.HasSuffix(each.Text, ".") {
			t.Errorf("statement %+v", each)
		}
		known[each.ID] = true
		if !slices.ContainsFunc(headings, func(heading heading) bool { return heading.topic == each.Topic }) {
			t.Errorf("no chapter for %+v", each)
		}
	}
}
