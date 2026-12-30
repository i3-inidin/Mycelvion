// Tests against the real program, as services/k10-masking describes it. How much it finds is measured with
// texts in which every value to protect is marked.

package presidio

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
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
		Memory      int               `json:"memory"`
	} `json:"program"`
}

// launched is the running program: its address, the name of its container, and the memory in MB that
// it may have.
type launched struct {
	address, name string
	limit         int
}

// launch starts the program with the rights and the memory that it has in an installation.
func launch(t *testing.T) launched {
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
	made := launched{name: "k10-masking-" + rand.Text(), limit: unit.Program.Memory}
	limit := strconv.Itoa(made.limit) + "m"
	options := []string{
		"--name", made.name, "--user", unit.Program.User, "--read-only", "--tmpfs", "/tmp", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges:true", "--memory", limit, "--memory-swap", limit,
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
	made.address = program.Address
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		response, err := http.Get("http://" + made.address + unit.Program.Health)
		if err != nil {
			continue
		}
		if _ = response.Body.Close(); response.StatusCode == http.StatusOK {
			return made
		}
	}
	t.Fatalf("the program does not answer\n%s", program.Log())
	return made
}

// held returns the MB of memory that the program holds. The system can take back at any time what it
// keeps of files, so that does not count.
func (l launched) held(t *testing.T) int {
	t.Helper()
	show := exec.Command("docker", "exec", l.name, "cat", "/sys/fs/cgroup/memory.stat") //nolint:gosec // own container
	text, err := show.Output()
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(text)) {
		if number, isIt := strings.CutPrefix(line, "anon "); isIt {
			held, err := strconv.Atoi(strings.TrimSpace(number))
			if err != nil {
				t.Fatal(err)
			}
			return held >> 20
		}
	}
	t.Fatalf("the system does not say what the program holds: %s", text)
	return 0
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

// patterned are the kinds of values that have a form of their own, in English and in German.
var patterned = []string{"EMAIL", "PHONE", "IBAN", "ID", "ADDRESS"}

// judge asks for the aim of K10 LLD 4, at least 95 percent of names and IDs, for every kind in question. If
// names are among them, the program knows the language of the texts, and leaves alone what has no mark.
func judge(t *testing.T, analyzer *Analyzer, set string, kinds ...string) {
	t.Helper()
	texts, expected := labelled(t, set)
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
		if len(values) == 0 && len(found[index]) != 0 && slices.Contains(kinds, "PERSON") {
			t.Errorf("%s: %q has nothing to protect, but %+v", set, texts[index], found[index])
		}
	}
	for _, kind := range kinds {
		recall := 1 - float64(len(missed[kind]))/float64(all[kind])
		t.Logf("%s: %.3f of %d values of the kind %s", set, recall, all[kind], kind)
		if all[kind] == 0 || recall < 0.95 {
			t.Errorf("%s: %.3f of %d values of the kind %s, missing %q", set, recall, all[kind], kind, missed[kind])
		}
	}
}

// readLong lets the program read a text that is longer than one request, and in which a character is no
// byte. The program reads one request after the other, and has to answer others in between.
func readLong(t *testing.T, analyzer *Analyzer) {
	t.Helper()
	long := strings.Repeat("Nothing to see here – 你好 😀.\n", 6_000)
	name := masking.Finding{Start: len(long) + len("Please ask "), End: len(long) + len("Please ask Anna Schmidt")}
	ctx, read := servicetest.Run(t), make(chan []masking.Finding, 1)
	go func() {
		found, err := analyzer.Find(ctx, []string{long + "Please ask Anna Schmidt about the invoice."})
		if err != nil {
			t.Errorf("in a long text: %v", err)
			found = [][]masking.Finding{nil}
		}
		read <- found[0]
	}()
	for {
		select {
		case found := <-read:
			if !covered(found, name) {
				t.Errorf("in a long text: %+v", found)
			}
			return
		default:
			if err := analyzer.look(ctx, againTime); err != nil {
				t.Errorf("while the program reads a long text: %v", err)
			}
		}
	}
}

func TestWhatTheProgramFinds(t *testing.T) {
	program := launch(t)
	analyzer := open(t, servicetest.New(t), program.address, "en")
	judge(t, analyzer, "english.txt", append([]string{"PERSON"}, patterned...)...)
	// The image has no model for German. What has a form of its own is found there all the same.
	judge(t, analyzer, "german.txt", patterned...)
	readLong(t, analyzer)
	if held := program.held(t); held > program.limit*3/4 {
		t.Errorf("the program holds %d of the %d MB that it may have, which is more than three quarters",
			held, program.limit)
	}
	// Nobody looks for names in German texts as long as there is no model. That must not go unnoticed.
	german := open(t, servicetest.New(t), program.address, "en", "de")
	if _, err := german.Find(servicetest.Run(t), []string{"Anna Schmidt"}); err == nil || german.state() == nil {
		t.Errorf("German: %v, %v", err, german.state())
	}
}
