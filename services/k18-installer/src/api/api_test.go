package api

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

// sample returns a report about an installation of which only the given findings are known.
func sample(t *testing.T, findings readiness.ByItem) readiness.Report {
	t.Helper()
	at := time.Date(2026, time.December, 30, 14, 3, 5, 0, time.UTC)
	return readiness.Report{
		Installation: "example", Run: wire.NewID(), Program: "1.0.0", Started: at, Completed: at.Add(time.Second),
		Items: readiness.Check(t.Context(), readiness.Known(findings)),
	}
}

func TestPeopleReadWhatIsWrongAndWhy(t *testing.T) {
	text := Text(sample(t, readiness.ByItem{
		readiness.Units: {
			readiness.Wrong("k05", "It could not be reached.", errors.New("no such host")),
			readiness.Right("", "42 units answer."),
		},
		readiness.Chain: {readiness.Right("", "It takes entries.")},
	}))
	for _, part := range []string{
		"Readiness of the installation example\nRun ",
		", 2026-12-30T14:03:05Z to 2026-12-30T14:03:06Z, program 1.0.0\n",
		"\nfail     R-01  Every unit answers under its own name and is ready\n" +
			"  fail     k05: It could not be reached.\n           no such host\n  pass     42 units answer.\n" +
			"  to do    Start every unit",
		" (guide, step 6, 7)\n\nunknown  R-02  ",
		"to nobody else. (guide, section 1)\n",
		"\nfail     R-01\nunknown  R-02, R-03, ",
		"question-path\npass     chain\n",
		"\nResult: fail. Something is wrong or missing.\n",
	} {
		if !strings.Contains(text, part) {
			t.Errorf("there is no %q in\n%s", part, text)
		}
	}
}

func TestAReportThatBreaksTheContractIsNotWritten(t *testing.T) {
	if _, err := Document(sample(t, nil)); err != nil {
		t.Error(err)
	}
	broken := sample(t, readiness.ByItem{readiness.Units: {{Result: "ok", SeenBy: readiness.Program, Text: "fine"}}})
	if text, err := Document(broken); err == nil {
		t.Errorf("a result that nobody knows is in the report\n%s", text)
	}
}
