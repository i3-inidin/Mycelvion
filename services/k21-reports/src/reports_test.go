// Tests of what people report about an agent, a tool or a component of the platform (K21 LLD 1).

package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// report returns the request with which a colleague reports something.
func report(kind, name string) request {
	return request{by: colleague, operation: "reportBehaviour", body: map[string]any{
		"subject_kind": kind, "subject": name, "run": some, "description": "it sends everything twice",
	}}
}

// taken is the answer to a report.
type taken struct {
	ID wire.ID `json:"id"`
}

func TestWhatAPersonReportsIsAnIncident(t *testing.T) {
	stage := start(t)
	stage.rules()
	wanted := report("agent", agent)
	wanted.key = "report-1"
	var first, again taken
	stage.must(wanted, &first)
	stage.must(wanted, &again)
	if first.ID == "" || first != again {
		t.Errorf("reports %q and %q", first.ID, again.ID)
	}
	incident := stage.listed(owner, nil)[0]
	if incident.Kind != signals.Reported || incident.Severity != rules.Medium || incident.Signals != 1 {
		t.Errorf("incident %+v", incident)
	}
	for _, by := range []request{{by: owner}, {component: "k08"}} {
		by.operation, by.incident = "getIncident", incident.ID
		var found desk.Detail
		stage.must(by, &found)
		signal := found.Signals[0]
		if signal.ID != first.ID || signal.Run != some || (signal.Description == "") != (by.component == "k08") {
			t.Errorf("%s%s: %+v", by.by, by.component, signal)
		}
	}
	want := []string{"reported medium", "opened medium", "consequence medium notify requested"}
	stage.wait("the entries", func() bool { return len(stage.changes(signals.Reported)) == len(want) })
	if proven := stage.changes(signals.Reported); !slices.Equal(proven, want) {
		t.Errorf("proven %q", proven)
	}
}

// What people see must reach K21 also when everything else stands still.
func TestPeopleReportWhileK14IsAway(t *testing.T) {
	kernel := trusttest.New(t)
	settings := storetest.Settings(t, kernel.Installation)
	settings["K14_ADDRESS"] = "https://127.0.0.1:1"
	stage := begin(t, kernel, settings)
	stage.rules()
	stage.must(report("agent", agent), nil)
	if found := stage.listed(owner, nil); len(found) != 1 || found[0].Kind != signals.Reported {
		t.Errorf("incidents %+v", found)
	}
}

func TestNobodySeesWhoReported(t *testing.T) {
	stage := start(t)
	stage.rules()
	stage.must(report("tool", "crm"), nil)
	incident := stage.listed(admin, nil)[0]
	var found map[string]any
	stage.must(request{by: admin, operation: "getIncident", incident: incident.ID}, &found)
	if text := fmt.Sprint(found); strings.Contains(text, string(colleague)) || !strings.Contains(text, "twice") {
		t.Errorf("incident %s", text)
	}
}

func TestAReportDoesNotSayWhetherTheAgentExists(t *testing.T) {
	stage := start(t)
	stage.rules()
	var made taken
	stage.must(report("agent", "a-zzzzzzzzzzzzzzzzzzzzzzzzzz"), &made)
	incident := stage.listed(admin, nil)[0]
	if made.ID == "" || len(incident.Owners) != 0 || incident.OwnersUnknown || len(stage.listed(owner, nil)) != 0 {
		t.Errorf("incident %+v", incident)
	}
}

// Nothing else tells K21 of a suspicion about the platform itself, such as a key in wrong hands.
func TestAReportAboutAComponentIsForOperations(t *testing.T) {
	stage := start(t)
	stage.rules()
	stage.must(report("component", "k22"), nil)
	incident := stage.listed(admin, nil)[0]
	if incident.Kind != signals.Reported || incident.Subject != (signals.Subject{Reference: "k22"}) ||
		len(incident.Owners) != 0 || incident.OwnersUnknown {
		t.Errorf("incident %+v", incident)
	}
	if code := stage.do(report("component", "crm"), nil); code != "invalid.request" {
		t.Errorf("a report about something that is no component: %q", code)
	}
}

func TestAReportWithoutItsProofIsNone(t *testing.T) {
	stage := start(t)
	stage.rules()
	stage.Chain.Fail("halted.provider")
	if code := stage.do(report("tool", "crm"), nil); code != "halted.evidence" {
		t.Errorf("answer %s", code)
	}
	if found := stage.listed(admin, nil); len(found) != 0 {
		t.Errorf("incidents %+v", found)
	}
}
