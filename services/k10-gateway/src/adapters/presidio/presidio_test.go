// Tests against the real program, as services/k10-masking describes it. How much it finds is measured with
// texts in which every value to protect is marked.

package presidio

import (
	"context"
	"encoding/json/v2"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
)

// described is what the tests need of the description of the program.
type described struct {
	Program struct {
		Image       string            `json:"image"`
		User        string            `json:"user"`
		Port        int               `json:"port"`
		Health      string            `json:"health"`
		Environment map[string]string `json:"environment"`
		Files       string            `json:"files"`
	} `json:"program"`
}

// launch starts the program with the rights that it has in an installation, and returns its address.
func launch(t *testing.T) string {
	t.Helper()
	const directory = "../../../../k10-masking"
	text, err := os.ReadFile(directory + "/unit.json")
	if err != nil {
		t.Fatal(err)
	}
	var unit described
	if err := json.Unmarshal(text, &unit); err != nil {
		t.Fatal(err)
	}
	configuration, err := os.ReadFile(directory + "/files/analyzer.yaml")
	if err != nil {
		t.Fatal(err)
	}
	options := []string{
		"--user", unit.Program.User, "--read-only", "--tmpfs", "/tmp", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges:true",
	}
	for name, value := range unit.Program.Environment {
		options = append(options, "--env", name+"="+strings.Replace(value, unit.Program.Files, "/input", 1))
	}
	program, err := containertest.Run(containertest.Program{
		Image: unit.Program.Image, Port: unit.Program.Port, Options: options,
		Files: map[string][]byte{"analyzer.yaml": configuration},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := program.Remove(); err != nil {
			t.Error(err)
		}
	})
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		response, err := http.Get("http://" + program.Address + unit.Program.Health)
		if err != nil {
			continue
		}
		if _ = response.Body.Close(); response.StatusCode == http.StatusOK {
			return program.Address
		}
	}
	t.Fatalf("the program does not answer\n%s", program.Log())
	return ""
}

// open returns the analyzer of a unit that reaches a program behind its companion.
func open(t *testing.T, installation *servicetest.Installation, program string, languages ...string) *Analyzer {
	t.Helper()
	opened := make(chan *Analyzer, 1)
	settings := map[string]string{"K10_MASKING_ADDRESS": installation.Program(Name, program, "k10")}
	build := func(_ context.Context, base *unit.Base) error {
		opened <- Open(base, base.Settings.Address("K10_MASKING_ADDRESS"), languages)
		return nil
	}
	if _, err := unittest.Run(t, installation, "k10", settings, build); err != nil {
		t.Fatal(err)
	}
	return <-opened
}

// marked is a value in a labelled text: [PERSON:Anna Schmidt].
var marked = regexp.MustCompile(`\[([A-Z]+):([^\]]+)\]`)

// labelled returns the texts of the test set with the places that have to be found.
func labelled(t *testing.T, name string) (texts []string, expected [][]masking.Finding) {
	t.Helper()
	content, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(content)) {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var text strings.Builder
		var places []masking.Finding
		rest := 0
		for _, match := range marked.FindAllStringSubmatchIndex(line, -1) {
			text.WriteString(line[rest:match[0]])
			start := text.Len()
			text.WriteString(line[match[4]:match[5]])
			places = append(places, masking.Finding{Start: start, End: text.Len(), Kind: line[match[2]:match[3]]})
			rest = match[1]
		}
		text.WriteString(line[rest:])
		texts, expected = append(texts, text.String()), append(expected, places)
	}
	return texts, expected
}

// covered reports whether every part of a value is found, no matter as what: it is replaced then.
func covered(found []masking.Finding, value masking.Finding) bool {
	place := value.Start
	for _, each := range slices.SortedFunc(slices.Values(found), func(a, b masking.Finding) int {
		return a.Start - b.Start
	}) {
		if each.Start <= place {
			place = max(place, each.End)
		}
	}
	return place >= value.End
}

// The aim of K10 LLD 4: at least 95 percent of names and IDs, and here of every other kind as well.
func TestWhatTheProgramFinds(t *testing.T) {
	program := launch(t)
	analyzer := open(t, servicetest.New(t), program, "en")
	texts, expected := labelled(t, "english.txt")
	found, err := analyzer.Find(servicetest.Run(t), texts)
	if err != nil {
		t.Fatal(err)
	}
	all, missed := map[string]int{}, map[string][]string{}
	for index, values := range expected {
		for _, value := range values {
			if all[value.Kind]++; !covered(found[index], value) {
				missed[value.Kind] = append(missed[value.Kind], texts[index][value.Start:value.End])
			}
		}
	}
	for kind, number := range all {
		recall := 1 - float64(len(missed[kind]))/float64(number)
		t.Logf("%s: %.3f of %d", kind, recall, number)
		if recall < 0.95 {
			t.Errorf("%s: only %.3f of %d are found, missing %q", kind, recall, number, missed[kind])
		}
	}
	for index, text := range texts {
		if len(expected[index]) == 0 && len(found[index]) != 0 {
			t.Errorf("%q has nothing to protect, but %+v", text, found[index])
		}
	}
	// A character is no byte, and a text can be longer than one request.
	long := strings.Repeat("Nothing to see here – 你好 😀.\n", 6_000)
	name := masking.Finding{Start: len(long) + len("Please ask "), End: len(long) + len("Please ask Anna Schmidt")}
	found, err = analyzer.Find(servicetest.Run(t), []string{long + "Please ask Anna Schmidt about the invoice."})
	if err != nil || !covered(found[0], name) {
		t.Errorf("in a long text: %+v, %v", found, err)
	}
	// The image has no model for German, so nobody finds names there. That must not go unnoticed.
	german := open(t, servicetest.New(t), program, "en", "de")
	if _, err := german.Find(servicetest.Run(t), texts); err == nil || german.state() == nil {
		t.Errorf("German: %v, %v", err, german.state())
	}
}
