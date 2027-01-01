package installation_test

import (
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

const repository = "../.."

// contracts are files of the repository that the tests need.
var contracts = []string{
	"contracts/k03-policies/default.cedar",
	"libs/go-trust/halt/generated/k14.halt.v1.json",
	"libs/go-trust/evidence/generated/k13.evidence.v1.json",
	"services/k05-assistant/src/api/generated/k05.assistant.v1.json",
	"services/k05-assistant/src/api/generated/k05.events.v1.json",
}

// load reads an installation with the given descriptions and the real contracts. A name with a slash is
// that of another file of a service.
func load(t *testing.T, units map[string]string) (*installation.Installation, error) {
	t.Helper()
	return installation.Load(directory(t, units))
}

// directory returns the files of an installation with these descriptions.
func directory(t *testing.T, units map[string]string) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range contracts {
		text, err := fs.ReadFile(os.DirFS(repository), name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: text}
	}
	for name, text := range units {
		if !strings.Contains(name, "/") {
			name += "/unit.json"
		}
		files["services/"+name] = &fstest.MapFile{Data: []byte(text)}
	}
	return files
}

// Two units provide the same contract only if both say that they are one of several. Whoever calls it knows
// both of them.
func TestSeveralUnitsProvideTheSame(t *testing.T) {
	for _, both := range []bool{true, false} {
		first := `{"unit": "k05-assistant", "workload": "k05", "provides": ["k05.assistant.v1"], "calls": []`
		if both {
			first += `, "one_of_several": true`
		}
		loaded, err := load(t, map[string]string{
			"k05-assistant": first + "}",
			"k05-second": `{"unit": "k05-second", "workload": "k05-second", "provides": ["k05.assistant.v1"],
				"calls": [], "one_of_several": true}`,
		})
		if (err == nil) != both {
			t.Errorf("the first says it too: %t; error %v", both, err)
		}
		if err != nil {
			continue
		}
		if found := loaded.Providers("k05.assistant.v1"); !slices.Equal(found, []string{"k05", "k05-second"}) {
			t.Errorf("provided by %q", found)
		}
	}
}

func TestTheUnitsOfTheRepositoryFitTheirContracts(t *testing.T) {
	loaded, err := installation.Load(os.DirFS(repository))
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.Configure(os.DirFS(repository)); err != nil {
		t.Error(err)
	}
	if edges := loaded.Edges(); !strings.Contains(edges, "k05-assistant (k05) provides k05.assistant.v1\n") {
		t.Errorf("the assistant is missing in\n%s", edges)
	}
	if !slices.Contains(loaded.Groups, "auditors") || !slices.IsSorted(loaded.Groups) {
		t.Errorf("the rules name the groups %q", loaded.Groups)
	}
}

func TestConnectionsFollowFromTheDescriptions(t *testing.T) {
	loaded, err := load(t, map[string]string{
		"k05-assistant": `{"unit": "k05-assistant", "workload": "k05", "provides": ["k05.assistant.v1"],
			"calls": ["k13.evidence.v1", "k14.halt.v1"], "publishes": "k05.events.v1"}`,
		"k14-halt": `{"unit": "k14-halt", "workload": "k14", "provides": ["k14.halt.v1"], "calls": []}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if provider := loaded.Provider("k14.halt.v1"); provider != "k14" {
		t.Errorf("K14's contract is provided by %q", provider)
	}
	if missing := loaded.Missing(); len(missing) != 1 || missing[0] != "k13.evidence.v1" {
		t.Errorf("missing: %q", missing)
	}
	if events := loaded.Events(); len(events) != 1 || events[0].Workload != "k05" {
		t.Errorf("units on the event transport: %v", events)
	}
}

// The descriptions of a companion, a program and a unit that uses it.
const (
	before = `{"unit": "k18-companion", "provides": [], "calls": ["k13.evidence.v1"], "companion": true}`
	cache  = `{"unit": "k05-cache", "workload": "k05-cache", "provides": [], "calls": [], "program": {
		"image": "example.org/cache:1.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"user": "1000:1000", "port": 6000, "health": "/", "memory": 64}}`
	usesCache = `{"unit": "k05-assistant", "workload": "k05", "provides": [], "calls": [],
		"programs": ["k05-cache"]}`
)

func TestAProgramBelongsToTheUnitsThatUseIt(t *testing.T) {
	loaded, err := load(t, map[string]string{
		"k18-companion": before, "k05-cache": cache, "k05-assistant": usesCache,
	})
	if err != nil {
		t.Fatal(err)
	}
	if users := loaded.Users("k05-cache"); len(users) != 1 || users[0] != "k05" {
		t.Errorf("the program is used by %q", users)
	}
	if loaded.Companion == nil || loaded.Contract("k13.evidence.v1") == nil {
		t.Error("the companion or its contract is missing")
	}
	other := `{"unit": "k06-controller", "workload": "k06", "provides": [], "calls": [], "programs": ["k05-cache"]}`
	open := strings.Replace(cache, `"calls": []`, `"calls": [], "outside": "its supplier"`, 1)
	second := strings.Replace(before, "k18-companion", "k18-second", 1)
	for fault, units := range map[string]map[string]string{
		"no unit may use the program k05-cache":               {"k18-companion": before, "k05-cache": cache},
		"nothing can stand before the program k05-cache":      {"k05-cache": cache, "k05-assistant": usesCache},
		"k05-assistant uses k05-cache, which is no program":   {"k18-companion": before, "k05-assistant": usesCache},
		"k06-controller uses k05-cache, which is no program":  {"k05-cache": cache, "k06-controller": other},
		"k05-cache is a program, so all it can do in the ins": {"k05-cache": open},
		"k18-companion and k18-second both stand before prog": {"k18-companion": before, "k18-second": second},
		"k05-assistant uses k05-cache, which is no program that": {
			"k18-companion": before, "k05-assistant": usesCache,
			"k05-cache": strings.Replace(cache, `"memory"`, `"everyone": true, "memory"`, 1),
		},
	} {
		if _, err := load(t, units); err == nil || !strings.Contains(err.Error(), fault) {
			t.Errorf("got %v, not %q", err, fault)
		}
	}
}

func TestAProgramNamesItsConsumersInOtherComponents(t *testing.T) {
	units := map[string]string{
		"k18-companion": before, "k05-assistant": usesCache,
		"k05-cache": strings.Replace(cache, `"memory"`, `"consumers": ["k01", "k06"], "memory"`, 1),
		"k06-controller": `{"unit": "k06-controller", "workload": "k06", "provides": [], "calls": [],
			"programs": ["k05-cache"]}`,
	}
	loaded, err := load(t, units)
	if err != nil {
		t.Fatal(err)
	}
	// K01 has no unit yet and may use the program all the same.
	if users := strings.Join(loaded.Users("k05-cache"), ","); users != "k01,k05,k06" {
		t.Errorf("the program is used by %q", users)
	}
	if edges := loaded.Edges(); !strings.Contains(edges, "  may be used by k01, k06\n") {
		t.Errorf("the consumers of the program are missing in\n%s", edges)
	}
}

func TestAProgramCallsOnlyWhatItsDescriptionNames(t *testing.T) {
	index := strings.NewReplacer("k05-cache", "k05-index", `"calls": []`,
		`"calls": ["k14.halt.v1"], "programs": ["k05-cache"]`).Replace(cache)
	units := map[string]string{
		"k18-companion": before, "k05-cache": cache, "k05-index": index,
		"k05-assistant": strings.Replace(usesCache, "k05-cache", "k05-index", 1),
		"k14-halt":      `{"unit": "k14-halt", "workload": "k14", "provides": ["k14.halt.v1"], "calls": []}`,
	}
	loaded, err := load(t, units)
	if err != nil {
		t.Fatal(err)
	}
	if users := loaded.Users("k05-cache"); len(users) != 1 || users[0] != "k05-index" {
		t.Errorf("the program is used by %q", users)
	}
	expected := map[string]string{"k05-cache": "", "k05-index": "k05-cache,k14"}
	for _, unit := range loaded.Units {
		want, isProgram := expected[unit.Workload]
		if reached := strings.Join(loaded.Reaches(unit), ","); isProgram && reached != want {
			t.Errorf("%s reaches %q, not %q", unit.Name, reached, want)
		}
	}
	if alone := loaded.Independent(); len(alone) != 1 || alone[0].Workload != "k05-cache" {
		t.Errorf("nobody else is needed by %+v", alone)
	}
	if edges := loaded.Edges(); !strings.Contains(edges, "calls k14.halt.v1 at k14\n  uses k05-cache\n") {
		t.Errorf("the calls of the program are missing in\n%s", edges)
	}
	units["k05-index"] = strings.Replace(index, "k14.halt.v1", "k05.assistant.v1", 1)
	if _, err := load(t, units); err == nil || !strings.Contains(err.Error(), "k05-index is not a consumer") {
		t.Errorf("a call that no contract allows: %v", err)
	}
}

func TestAProgramCanHaveADatabaseAndMakesItsTables(t *testing.T) {
	const image = "example.org/cache-tools:1.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	preparing := strings.Replace(cache, `"memory"`,
		`"prepares": {"image": "`+image+`", "commands": [["/bin/setup", "tables"]]}, "memory"`, 1)
	keeping := strings.Replace(preparing, `"calls": []`, `"calls": [], "database": true`, 1)
	units := map[string]string{"k18-companion": before, "k05-cache": keeping, "k05-assistant": usesCache}
	loaded, err := load(t, units)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range loaded.Units {
		if unit.Program == nil {
			continue
		}
		prepares := unit.Program.Prepares
		if unit.Keeper != "k05-cache" || prepares == nil || prepares.Image != image || len(prepares.Commands) != 1 {
			t.Errorf("the program is %+v, prepared by %+v", unit, prepares)
		}
	}
	if alone := loaded.Independent(); len(alone) != 0 {
		t.Errorf("a program with a database needs nobody: %+v", alone)
	}
	units["k05-cache"] = preparing
	if _, err := load(t, units); err == nil || !strings.Contains(err.Error(), "k05-cache/unit.json") {
		t.Errorf("tables without a database: %v", err)
	}
}

func TestUnitsOfOneProgramShareWhatTheFirstOneHas(t *testing.T) {
	const first = `{"unit": "k05-assistant", "workload": "k05", "provides": ["k05.assistant.v1"], "calls": [],
		"database": true}`
	const further = `{"unit": "k05-assistant", "part": "memory", "workload": "k05-memory", "provides": [],
		"calls": ["k14.halt.v1"], "database": true}`
	loaded, err := load(t, map[string]string{"k05-assistant": first, "k05-assistant/unit.memory.json": further})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Units) != 2 || loaded.Units[0].Workload != "k05" || loaded.Units[0].Part != "" {
		t.Fatalf("units %+v", loaded.Units)
	}
	if memory := loaded.Units[1]; memory.Part != "memory" || memory.Keeper != "k05" || memory.Component() != "k05" {
		t.Errorf("the further unit is %+v", memory)
	}
	poor := strings.Replace(first, `,
		"database": true`, "", 1)
	configured := strings.Replace(further, `"database"`, `"configuration": "k05.assistant.v1", "database"`, 1)
	for fault, units := range map[string]map[string]string{
		"k05-assistant has the part memory, but no first unit": {"k05-assistant/unit.memory.json": further},
		"but its first unit has none": {
			"k05-assistant": poor, "k05-assistant/unit.memory.json": further,
		},
		"another configuration than its first unit": {
			"k05-assistant": first, "k05-assistant/unit.memory.json": configured,
		},
		"belongs into unit.memory.json": {"k05-assistant": first, "k05-assistant/unit.other.json": further},
		"belongs into unit.json":        {"k05-assistant/unit.memory.json": first},
	} {
		if _, err := load(t, units); err == nil || !strings.Contains(err.Error(), fault) {
			t.Errorf("got %v, not %q", err, fault)
		}
	}
}

func TestUnitsOfOneComponentCanShareADatabase(t *testing.T) {
	const keeper = `{"unit": "k05-assistant", "workload": "k05", "provides": ["k05.assistant.v1"], "calls": [],
		"database": true}`
	const other = `{"unit": "k05-memory", "workload": "k05-memory", "provides": [], "calls": [],
		"database_of": "k05"}`
	loaded, err := load(t, map[string]string{"k05-assistant": keeper, "k05-memory": other})
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range loaded.Units {
		if unit.Keeper != "k05" {
			t.Errorf("%s works with the database of %q", unit.Name, unit.Keeper)
		}
	}
	poor := strings.Replace(keeper, `"database": true`, `"instances": 3`, 1)
	for name, units := range map[string]map[string]string{
		"a unit without a database": {"k05-assistant": poor, "k05-memory": other},
		"a unit that is not there":  {"k05-memory": other},
		"a unit that has none of its own": {
			"k05-assistant": keeper, "k05-memory": other,
			"k05-index": strings.NewReplacer("k05-memory", "k05-index", `"k05"`, `"k05-memory"`).Replace(other),
		},
		"another component": {
			"k05-assistant": keeper, "k14-halt": strings.ReplaceAll(other, "k05-memory", "k14-halt"),
		},
	} {
		if _, err := load(t, units); err == nil || !strings.Contains(err.Error(), "works with the database of") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhatPeopleRunThemselvesIsNotPartOfAnInstallation(t *testing.T) {
	for name, text := range map[string]string{
		"k13-verifier": `{"unit": "k13-verifier", "provides": [], "calls": [], "standalone": true}`,
		"k01-web":      `{"unit": "k01-web", "provides": [], "calls": [], "served_by": "k01-access"}`,
	} {
		loaded, err := load(t, map[string]string{name: text})
		if err != nil {
			t.Fatal(err)
		}
		if len(loaded.Units) != 0 {
			t.Errorf("%s: units %+v", name, loaded.Units)
		}
		for _, more := range []string{
			`"calls": ["k14.halt.v1"]`, `"calls": [], "database": true`, `"calls": [], "workload": "` + name + `"`,
		} {
			wrong := strings.Replace(text, `"calls": []`, more, 1)
			if _, err := load(t, map[string]string{name: wrong}); err == nil {
				t.Errorf("an installation takes %s", wrong)
			}
		}
	}
}

func TestOnlyK01LetsSomebodyInFromOutside(t *testing.T) {
	const access = `{"unit": "k01-access", "workload": "k01", "provides": [], "calls": [], "door": "people"}`
	loaded, err := load(t, map[string]string{"k01-access": access})
	if err != nil {
		t.Fatal(err)
	}
	if edges := loaded.Edges(); !strings.Contains(edges, "lets in from outside: people\n") {
		t.Errorf("the door is missing in\n%s", edges)
	}
	for name, wrong := range map[string]struct{ text, fault string }{
		"k05-assistant": {
			`{"unit": "k05-assistant", "workload": "k05", "provides": [], "calls": [], "door": "people"}`,
			"k05-assistant lets in people from outside, but only K01",
		},
		"k01-front": {
			`{"unit": "k01-front", "workload": "k01-front", "provides": [], "calls": [], "door": "people"}`,
			"k01-access and k01-front both let in people",
		},
		"k01-voice": {
			`{"unit": "k01-voice", "workload": "k01-voice", "provides": [], "calls": [], "door": "everybody"}`,
			"k01-voice/unit.json",
		},
	} {
		_, err := load(t, map[string]string{"k01-access": access, name: wrong.text})
		if err == nil || !strings.Contains(err.Error(), wrong.fault) {
			t.Errorf("got %v, not %q", err, wrong.fault)
		}
	}
}

func TestAProgramForEveryoneBringsItsFiles(t *testing.T) {
	loaded, err := installation.Load(os.DirFS(repository))
	if err != nil {
		t.Fatal(err)
	}
	if users := loaded.Users("k15-collector"); len(users) != len(loaded.Units) {
		t.Errorf("%d of %d units use the collector", len(users), len(loaded.Units))
	}
	for _, unit := range loaded.Units {
		if unit.Workload == "k15-collector" && !strings.Contains(
			string(unit.Program.Content["collector.yaml"]), "receivers:") {
			t.Errorf("the collector has the files %v", unit.Program.Content)
		}
	}
}

func TestADocumentConfiguresAUnitOnlyWhenItFitsTheContract(t *testing.T) {
	const (
		configured = `{"unit": "k05-assistant", "workload": "k05", "provides": [], "calls": [],
			"configuration": "k05.configuration.v1"}`
		form = `{"contract": "k05.configuration.v1", "version": "0.1.0", "consumers": ["k05"], "schema": "document",
			"schemas": {"$defs": {"document": {"type": "object", "required": ["areas"]}}}}`
		place = "k05-assistant/tests/configuration.json"
	)
	files := map[string]string{
		"k05-assistant": configured, "k05-assistant/src/config/generated/k05.configuration.v1.json": form,
	}
	loaded, err := load(t, files)
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.Configure(directory(t, files)); err == nil || !strings.Contains(err.Error(), place) {
		t.Errorf("without a document: %v", err)
	}
	files[place] = `{"area": "works"}`
	if err := loaded.Configure(directory(t, files)); err == nil || !strings.Contains(err.Error(), place) {
		t.Errorf("with a document of another form: %v", err)
	}
	files[place] = `{"areas": ["works"]}`
	if err := loaded.Configure(directory(t, files)); err != nil {
		t.Fatal(err)
	}
	if text := string(loaded.Units[0].Document); text != files[place] {
		t.Errorf("the unit gets %s", text)
	}
}

func TestConnectionsThatNoContractAllowsAreFaults(t *testing.T) {
	const assistant = `{"unit": "k05-assistant", "workload": "k05", "provides": ["k05.assistant.v1"], "calls": []}`
	for name, wrong := range map[string]struct{ unit, text, fault string }{
		"contract that nobody has": {
			"k09-ingest", `{"unit": "k09-ingest", "workload": "k09-ingest", "provides": ["k09.x.v1"], "calls": []}`,
			"k09-ingest names k09.x.v1, which no service",
		},
		"call without being a consumer": {
			"k14-halt", `{"unit": "k14-halt", "workload": "k14", "provides": ["k14.halt.v1"],
				"calls": ["k05.assistant.v1"]}`, "k14-halt is not a consumer of k05.assistant.v1",
		},
		"contract of another component": {
			"k06-controller", `{"unit": "k06-controller", "workload": "k06", "provides": ["k14.halt.v1"], "calls": []}`,
			"k06-controller provides k14.halt.v1 of another component",
		},
		"contract with two providers": {
			"k05-second", `{"unit": "k05-second", "workload": "k05-second", "provides": ["k05.assistant.v1"],
				"calls": []}`, "k05.assistant.v1 is provided by",
		},
		"workload twice": {
			"k05-second", `{"unit": "k05-second", "workload": "k05", "provides": ["k05.events.v1"], "calls": []}`,
			"have the same workload",
		},
		"workload of another component": {
			"k06-controller", `{"unit": "k06-controller", "workload": "k07", "provides": ["k14.halt.v1"], "calls": []}`,
			"k06-controller has the workload of another component",
		},
		"events of another component": {
			"k06-controller", `{"unit": "k06-controller", "workload": "k06", "provides": ["k14.halt.v1"], "calls": [],
				"publishes": "k05.events.v1"}`, "cannot publish the events",
		},
		"subject that is not in the contract": {
			"k12-experience", `{"unit": "k12-experience", "workload": "k12", "provides": ["k14.halt.v1"], "calls": [],
				"follows": [{"contract": "k05.events.v1", "subject": "mycelvion.k05.nothing"}]}`, "has no subject",
		},
		"events for others": {
			"k06-controller", `{"unit": "k06-controller", "workload": "k06", "provides": ["k14.halt.v1"], "calls": [],
				"watches": [{"contract": "k05.events.v1", "subject": "mycelvion.k05.answers"}]}`,
			"k06 is not a consumer of k05.events.v1",
		},
		"checks of files that nobody has": {
			"k05-cache", strings.Replace(cache, `"memory"`, `"checks": [["/bin/check"]], "memory"`, 1),
			"k05-cache/unit.json",
		},
		"field that nobody knows": {
			"k06-controller", `{"unit": "k06-controller", "workload": "k06", "provides": ["k14.halt.v1"], "calls": [],
				"replicas": 3}`, "k06-controller/unit.json",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, map[string]string{"k05-assistant": assistant, wrong.unit: wrong.text})
			if err == nil || !strings.Contains(err.Error(), wrong.fault) {
				t.Errorf("got %v, not %q", err, wrong.fault)
			}
		})
	}
}
