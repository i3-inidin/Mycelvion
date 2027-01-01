// Tests of the list of who gets tokens for whom, with the units of this repository.

package main

import (
	"bytes"
	"encoding/json/v2"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

// audiences starts the program with the given options, compares what it returns, and gives back what it says.
func audiences(t *testing.T, expected int, options ...string) string {
	t.Helper()
	var output, problems bytes.Buffer
	returned := run(t.Context(), append([]string{"audiences"}, options...), &output, &problems)
	if returned != expected {
		t.Errorf("the program returned %d instead of %d\n%s%s", returned, expected, &output, &problems)
	}
	return output.String() + problems.String()
}

// documentOfK02 returns the path of a configuration of K02 with this list.
func documentOfK02(t *testing.T, s *stage, listed []installation.Audience) string {
	t.Helper()
	text, err := json.Marshal(map[string]any{
		"areas": []string{"default"}, "connections": []string{}, "audiences": listed,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s.file("k02.json", text)
}

func TestAudiencesAreWrittenAsK02ReadsThem(t *testing.T) {
	s := newStage(t)
	text := audiences(t, pass, "-package", repository)
	contains(t, text, "{\n  \"audiences\": [\n    {\"name\": \"", "    {\"name\": \"k01\", \"for\": [\"k0", "]},\n")
	var written struct {
		Audiences []installation.Audience `json:"audiences"`
	}
	if err := json.Unmarshal([]byte(text), &written); err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	listed := written.Audiences
	path := documentOfK02(t, s, listed)
	contains(t, audiences(t, pass, "-package", repository, "-document", path),
		"Tokens in the configuration of K02, "+path+"\n", "right      tokens of k01\n", "Different: 0.\n")

	// K05 loses K09 and gets K22, K02 is not there at all, and somebody is there whom no unit knows.
	listed = slices.DeleteFunc(listed, func(each installation.Audience) bool { return each.Name == "k02" })
	for index, each := range listed {
		if each.Name == "k05" {
			others := slices.DeleteFunc(each.For, func(component string) bool { return component == "k09" })
			listed[index].For = slices.Concat(others, []string{"k22"})
		}
	}
	listed = append(listed, installation.Audience{Name: "k05-former", For: []string{"k10"}})
	contains(t, audiences(t, fail, "-package", repository, "-document", documentOfK02(t, s, listed)),
		"different  tokens of k02\n           for k03: missing\n",
		"different  tokens of k05\n           for k09: missing\n"+
			"           for k22: not needed by any unit of this release\n",
		"different  tokens of k05-former\n           for k10: not needed by any unit of this release\n",
		"right      tokens of k01\n", "Different: 3.\n", "left as it is")
}

func TestAudiencesNeedAPackageAndADocumentThatK02Takes(t *testing.T) {
	s := newStage(t)
	entry := installation.Audience{Name: "k05", For: []string{"k09"}}
	twice := documentOfK02(t, s, []installation.Audience{entry, entry})
	for sentence, options := range map[string][]string{
		"the option -package is missing":  nil,
		"audiences takes only options":    {"-package", repository, "installation.json"},
		"the descriptions of the units: ": {"-package", t.TempDir()},
		"no unit in the package needs":    {"-package", release(t, "k13-acceptor")},
		"read the configuration of K02: ": {"-package", repository, "-document", nowhere},
		"K02 would not start with":        {"-package", repository, "-document", documentOfK02(t, s, nil)},
		"k05 stands twice in audiences":   {"-package", repository, "-document", twice},
	} {
		contains(t, audiences(t, notDone, options...), "mycelvion-installer: ", sentence)
	}
}
