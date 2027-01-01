package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// nowhere is a path at which no file can be made.
const nowhere = "/dev/null/state"

func TestTheReportNamesEveryItem(t *testing.T) {
	s := newStage(t)
	s.units["k14-halt"] = []string{s.unit("k14-halt", works), s.unit("k14-halt", works)}
	report := s.check(unknown)
	report.says("R-01", "pass", "k22: It has proved its name, and the check has a certificate from it.")
	report.says("R-01", "pass", "Other units that have proved their names and are ready: 2.")
	report.says("R-05", "unknown", "This version of the program does not look at it.")
	report.says("R-12", "unknown", "nobody has confirmed it")
	report.says("R-17", "unknown", "nobody has confirmed it")
	if report.Result != "unknown" || len(report.Items) != 21 {
		t.Errorf("%d items with the result %s", len(report.Items), report.Result)
	}
	for _, item := range report.Items {
		if passed := item.Result == "pass"; passed != (item.ID == "R-01") {
			t.Errorf("%s has the result %s", item.ID, item.Result)
		}
		if named := item.ToDo != ""; named == (item.Result == "pass") {
			t.Errorf("%s with the result %s says to do %q", item.ID, item.Result, item.ToDo)
		}
	}
	if !strings.Contains(report.text, "\nResult: unknown. Nothing wrong was seen") {
		t.Errorf("the result is not named in\n%s", report.text)
	}
}

func TestAUnitHasToProveItsName(t *testing.T) {
	s := newStage(t)
	other, err := localca.New("test", "https://k22.test")
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := other.Identity(t.Context(), "k05-assistant")
	if err != nil {
		t.Fatal(err)
	}
	revoked := s.Identity("k05-assistant")
	if err := s.Authority.Revoke(revoked.Certificate().SerialNumber.Text(16)); err != nil {
		t.Fatal(err)
	}
	right := s.units["k05-assistant"][0]
	for sentence, addresses := range map[string][]string{
		"k05-assistant: Another component of the installation answers": {s.unit("k09-retrieval", works)},
		"k05-assistant: Its certificate is revoked.":                   {s.stranger(revoked)},
		"k05-assistant: What answers at its address has no valid":      {s.stranger(stranger)},
		"k05-assistant: It did not answer, or it did not prove its":    {s.nobody()},
		"k05-assistant: It did not answer, or it did not prove":        {right, s.nobody()},
	} {
		report := s.with(addresses...).check(fail)
		report.says("R-01", "fail", sentence)
		report.says("R-01", "fail", addresses[len(addresses)-1]+": ")
		report.says("R-01", "pass", "k22: It has proved its name")
	}
}

func TestAUnitThatIsNotReadyFails(t *testing.T) {
	s := newStage(t)
	since, err := wire.ParseTimestamp("2026-12-31T08:00:00.000Z")
	if err != nil {
		t.Fatal(err)
	}
	alone := s.unit("k05-assistant", unit.State{Since: since})
	waiting := s.unit("k05-assistant", unit.State{Since: since, WaitsFor: []unit.Missing{
		{Component: "k13", Code: "k05.halted.evidence"},
		{Component: "k18-database", Code: "k05.unavailable.provider"},
		{Component: "k13", Code: "k05.unavailable.provider"},
	}})
	right := s.units["k05-assistant"][0]
	for sentence, addresses := range map[string][]string{
		"k05-assistant: It is not ready, because it waits for k13, k18-database.":          {waiting},
		waiting + ": not ready since 2026-12-31T08:00:00.000Z, waits for k13 (k05.halted.": {right, waiting},
		"k05-assistant: It is not ready, and it waits for no other component.":             {right, alone},
	} {
		s.with(addresses...).check(fail).says("R-01", "fail", sentence)
	}
}

func TestAUnitThatDoesNotSayHowItIsStaysUnknown(t *testing.T) {
	const sentence = "k05-assistant: It has proved its name, but it did not say whether it is ready."
	s := newStage(t)
	strange := s.Listen("k05-assistant", true, http.NotFoundHandler())
	older := s.Serve("k05-assistant", server.Settings{Catalogue: servicetest.Catalogue(t, "k05")})
	for cause, address := range map[string]string{
		"k18.internal.bad_response": strange, "k05.invalid.not_found": older,
	} {
		report := s.with(address).check(unknown)
		report.says("R-01", "unknown", sentence)
		report.says("R-01", "unknown", cause)
	}
	report := s.with(older, s.nobody()).check(fail)
	report.says("R-01", "fail", "k05-assistant: It did not answer, or it did not prove its name.")
	report.says("R-01", "fail", "k05.invalid.not_found")
}

func TestWithoutACertificateLittleCanBeSeen(t *testing.T) {
	other, err := localca.New("test", "https://k22.test")
	if err != nil {
		t.Fatal(err)
	}
	s := newStage(t)
	right := s.units["k22"]
	for sentence, address := range map[string]string{
		"k22: It could not be reached, or it did not prove its name.":       s.nobody(),
		"k22: Its trust bundle does not fit the bundle key that the check ": s.authority(other),
	} {
		s.units["k22"] = []string{address}
		report := s.check(fail, "-confirm", "R-13=repository example/operations")
		report.says("R-01", "fail", sentence)
		report.says("R-01", "unknown", "it could not look at the other units")
		report.says("R-13", "pass", "repository example/operations")
	}
	s.units["k22"], s.credential = right, s.file("credential", []byte("of somebody else"))
	report := s.check(unknown)
	report.says("R-01", "unknown", "k22: It answers, but it gave the check no certificate.")
	report.says("R-01", "unknown", "CREDENTIAL_INVALID (status 403)")
}

func TestTheNextCheckNeedsNoNewCredential(t *testing.T) {
	s := newStage(t)
	state := filepath.Join(t.TempDir(), "identity.pem")
	s.check(unknown, "-state", state).says("R-01", "pass", "and are ready: 1.")
	s.check(unknown, "-state", state).says("R-01", "pass", "and are ready: 1.")
	s.check(unknown).says("R-01", "unknown", "no certificate is kept over a restart")
}

func TestPeopleConfirmWhatNoProgramSees(t *testing.T) {
	report := newStage(t).check(unknown, "-confirm", "R-12=safe 4, folder 7", "-confirm", "R-14= minutes of 12 May ")
	report.says("R-12", "pass", "safe 4, folder 7")
	report.says("R-14", "pass", "minutes of 12 May")
	report.says("R-13", "unknown", "nobody has confirmed it")
	if !strings.Contains(report.text, "confirmed by a person: safe 4, folder 7") {
		t.Errorf("the report does not say who has seen it:\n%s", report.text)
	}
}

func TestTheCommandLineHasToBeUnderstood(t *testing.T) {
	const command = "readiness"
	s := newStage(t)
	twice := s.file("twice.json", []byte(`{"installation": "test", "units": [
		{"workload": "k22", "addresses": ["https://k22"]}, {"workload": "k22", "addresses": ["https://k22"]}]}`))
	alone := s.file("alone.json", []byte(`{"installation": "test", "units": [
		{"workload": "k05", "addresses": ["https://k05"]}]}`))
	right, kept := s.description(), s.file("report.json", []byte("the last one"))
	whole := []string{"-bundle-key", s.key, "-credential", s.credential}
	for sentence, arguments := range map[string][]string{
		"say what to do":                     {},
		"audiences, transport, prepare and readiness; ": {"install", right},
		"name the file of one installation":  {command},
		"read a file":                        {command, right + ".gone"},
		"the file about the installation: ":  {command, s.key},
		"k22 stands twice in the file":       {command, twice},
		"the installation has no k22":        {command, alone},
		"the option -bundle-key is missing":  {command, right},
		"the program needs a credential for": {command, "-bundle-key", s.key, right},
		"bundle key is not PEM":              {command, "-bundle-key", s.credential, right},
		"R-12, R-13, R-14, R-17, R-18":       {command, "-confirm", "R-01=all good", right},
		"say where the record for R-12 is":   {command, "-confirm", "R-12", right},
		"flag provided but not defined":      {command, "-repair", right},
		"make a file for the report: ":       append(append([]string{command, "-report", kept}, whole...), right),
		"the check has no certificate: ":     append(append([]string{command, "-state", nowhere}, whole...), right),
	} {
		var output, problems bytes.Buffer
		if returned := run(t.Context(), arguments, &output, &problems); returned != notDone {
			t.Errorf("%q: the program returned %d", arguments, returned)
		}
		if !strings.Contains(problems.String(), sentence) || output.Len() > 0 {
			t.Errorf("there is no %q in %s%s", sentence, &problems, &output)
		}
	}
	if text, err := os.ReadFile(kept); err != nil || string(text) != "the last one" { //nolint:gosec // of this test
		t.Errorf("the file that existed is now %q, %v", text, err)
	}
}

func TestTheProgramSaysWhatItNeeds(t *testing.T) {
	for _, arguments := range [][]string{{"-help"}, {"readiness", "-help"}} {
		var output, problems bytes.Buffer
		if returned := run(t.Context(), arguments, &output, &problems); returned != pass || problems.Len() > 0 {
			t.Errorf("the program returned %d and says %s", returned, &problems)
		}
		for _, sentence := range []string{"installer readiness [options]", "-bundle-key file", "-confirm item=record"} {
			if !strings.Contains(output.String(), sentence) {
				t.Errorf("there is no %q in\n%s", sentence, &output)
			}
		}
	}
}

func TestTheHelpOfOneCommandLeavesOutTheOther(t *testing.T) {
	var output, problems bytes.Buffer
	if returned := run(t.Context(), []string{"prepare", "-h"}, &output, &problems); returned != pass {
		t.Errorf("the program returned %d and says %s", returned, &problems)
	}
	if text := output.String(); !strings.Contains(text, "-package directory") || strings.Contains(text, "-confirm") {
		t.Errorf("the help is\n%s", text)
	}
}

func TestWithoutAReportNoFileIsLeft(t *testing.T) {
	s := newStage(t)
	path := filepath.Join(t.TempDir(), "report.json")
	var output, problems bytes.Buffer
	returned := run(t.Context(), []string{
		"readiness", "-bundle-key", s.key, "-credential", s.credential, "-state", nowhere, "-report", path,
		s.description(),
	}, &output, &problems)
	if _, err := os.Stat(path); returned != notDone || !os.IsNotExist(err) {
		t.Errorf("the program returned %d, and the file is there: %v", returned, err)
	}
}
