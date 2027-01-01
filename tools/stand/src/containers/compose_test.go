package containers

import (
	"encoding/json/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// composed returns the containers of a stand with the units of the repository.
func composed(t *testing.T, change func(units *installation.Installation)) file {
	t.Helper()
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	change(units)
	text, err := New(units, "/stand", "test", []string{"k01-front"}).composeFile()
	if err != nil {
		t.Fatal(err)
	}
	var content file
	if err := json.Unmarshal(text, &content); err != nil {
		t.Fatal(err)
	}
	return content
}

// hasSettings compares settings of a container; an empty value means that it must not have the setting.
func hasSettings(t *testing.T, container service, expected map[string]string) {
	t.Helper()
	for setting, value := range expected {
		if got := container.Environment[setting]; got != value {
			t.Errorf("%s is %q, not %q", setting, got, value)
		}
	}
}

func TestEveryContainerIsShutIn(t *testing.T) {
	outward := map[string]bool{}
	content := composed(t, func(units *installation.Installation) {
		for index := range units.Units {
			if units.Units[index].Workload == "k10" {
				units.Units[index].Outside = "model providers"
			}
			outward[units.Units[index].Workload] = units.Units[index].Outside != "" || units.Units[index].Door != ""
		}
	})
	if !content.Networks[platform].Internal {
		t.Error("the network of the platform has a way to the outside")
	}
	addresses := map[string]string{}
	for name, each := range content.Services {
		if len(each.Dropped) != 1 || each.Dropped[0] != "ALL" || len(each.Security) == 0 {
			t.Errorf("%s has rights: %+v", name, each)
		}
		_, inside := each.Networks[platform]
		if foreign(name) {
			if inside {
				t.Errorf("%s is in the network of the platform", name)
			}
			continue
		}
		if !inside || !each.ReadOnly {
			t.Errorf("%s is not closed or not in the network of the platform: %+v", name, each)
		}
		if _, reaches := each.Networks[openNetwork]; reaches != outward[name] {
			t.Errorf("%s reaches the outside: %v", name, reaches)
		}
		address := each.Networks[platform].Address
		if other, taken := addresses[address]; taken {
			t.Errorf("%s and %s have the address %s", name, other, address)
		}
		addresses[address] = name
	}
}

// foreign reports whether a container has no place in the network of the platform.
func foreign(name string) bool {
	return strings.HasSuffix(name, "-program") || strings.HasSuffix(name, "-owner") ||
		strings.HasSuffix(name, preparing) ||
		slices.Contains([]string{outside.CustomerName, outside.ProviderName, supplierName}, name)
}

func TestTheOutsideWorldIsKnownByItsNames(t *testing.T) {
	content := composed(t, func(*installation.Installation) {})
	provider, customer := content.Services[outside.ProviderName], content.Services[outside.CustomerName]
	if len(provider.Networks) != 1 || !content.Networks[outside.ProviderName].Internal {
		t.Errorf("Keycloak is in %v", provider.Networks)
	}
	if len(provider.Settings) != 1 || !strings.HasSuffix(provider.Settings[0], outside.AdministratorFile) {
		t.Errorf("Keycloak reads the settings %q", provider.Settings)
	}
	if aliases := customer.Networks[openNetwork].Aliases; !slices.Equal(aliases, []string{"idm.example.org"}) {
		t.Errorf("the program before Keycloak is known as %q", aliases)
	}
	if aliases := content.Services[supplierName].Networks[openNetwork].Aliases; !slices.Equal(
		aliases, []string{"tsa.example.org", "erp.example.org", "models.example.org"},
	) {
		t.Errorf("those from whom the operator buys are known as %q", aliases)
	}
	if last := customer.Entry[len(customer.Entry)-1]; last != "customer" || customer.Volumes[0].Target != "/stand" {
		t.Errorf("the program before Keycloak runs %q from %+v", customer.Entry, customer.Volumes)
	}
}

func TestAnOuterDoorHasAHostAndItsCertificate(t *testing.T) {
	content := composed(t, func(*installation.Installation) {})
	entrance := content.Services["k01"]
	if aliases := entrance.Networks[openNetwork].Aliases; !slices.Equal(aliases, []string{"mycelvion.example.org"}) {
		t.Errorf("K01 is known outside as %q", aliases)
	}
	hasSettings(t, entrance, map[string]string{
		"MYCELVION_K01_OUTSIDE_LISTEN":           ":443",
		"MYCELVION_K01_OUTSIDE_CERTIFICATE_FILE": "/run/door/identity.pem",
		"MYCELVION_K01_ISSUER":                   "https://mycelvion.example.org",
	})
	last := entrance.Volumes[len(entrance.Volumes)-1]
	if last.Target != "/run/door" || !last.ReadOnly || !strings.HasSuffix(last.Source, "outside/doors/people") {
		t.Errorf("K01 finds the certificate in %+v", last)
	}
}

func TestAProgramIsReachedOnlyThroughItsCompanion(t *testing.T) {
	content := composed(t, func(units *installation.Installation) {
		units.Units = append(units.Units, installation.Unit{Name: "k05-cache", Workload: "k05-cache",
			Program: &installation.Program{
				Image: "cache:1.0", User: "1000:1001", Port: 6000, Health: "/ready", Data: "/var/cache", Memory: 900,
				Temporary: []string{"/tmp"},
			}})
		for index := range units.Units {
			if units.Units[index].Workload == "k05" {
				units.Units[index].Programs = []string{"k05-cache"}
			}
		}
	})
	companion, program := content.Services["k05-cache"], content.Services["k05-cache-program"]
	hasSettings(t, companion, map[string]string{
		"MYCELVION_K18_PROGRAM":         "k05-cache",
		"MYCELVION_K05_K22_ADDRESS":     "https://k22:8443",
		"MYCELVION_K05_K13_ADDRESS":     "https://k13:8443",
		"MYCELVION_K05_PROGRAM_ADDRESS": "k05-cache-program:6000",
		"MYCELVION_K05_PROGRAM_CALLERS": "k05",
		"MYCELVION_K05_PROGRAM_HEALTH":  "/ready",
	})
	if len(program.Networks) != 1 || len(companion.Networks) != 2 || !content.Networks["k05-cache"].Internal {
		t.Errorf("the program is in %v, its companion in %v", program.Networks, companion.Networks)
	}
	if !program.ReadOnly || program.User != "1000:1001" || program.Memory != "900m" || len(program.Dropped) != 1 {
		t.Errorf("the program runs as %+v", program)
	}
	if expected := []string{"/tmp:uid=1000,gid=1001,mode=0700"}; !slices.Equal(program.Temporary, expected) {
		t.Errorf("the program can write to %q", program.Temporary)
	}
	owner := content.Services["k05-cache-owner"]
	if len(program.Volumes) != 1 || len(owner.Volumes) != 1 || owner.NetworkMode != "none" || len(program.After) != 1 {
		t.Errorf("the data of the program: %+v, prepared by %+v", program.Volumes, owner)
	}
	hasSettings(t, content.Services["k05"], map[string]string{
		"MYCELVION_K05_K05_CACHE_ADDRESS": "https://k05-cache:8443",
	})
}

func TestAProgramCallsThroughItsCompanion(t *testing.T) {
	described := installation.Program{Image: "x:1.0", User: "1000:1000", Port: 6000, Health: "/", Memory: 64}
	divided := described
	divided.Paths = map[string]int{"/v1/traces": 6002, "/intake": 6001}
	content := composed(t, func(units *installation.Installation) {
		units.Units = append(units.Units,
			installation.Unit{Name: "k05-cache", Workload: "k05-cache", Program: &divided},
			installation.Unit{Name: "k05-index", Workload: "k05-index", Program: &described,
				Programs: []string{"k05-cache"}, Calls: []string{"k14.halt.v1"}})
	})
	companion := content.Services["k05-index"]
	hasSettings(t, companion, map[string]string{
		"MYCELVION_K05_PROGRAM_REACHES":         "k05-cache,k14",
		"MYCELVION_K05_PROGRAM_OUTBOUND_LISTEN": "companion:8480",
		"MYCELVION_K05_K05_CACHE_ADDRESS":       "https://k05-cache:8443",
		"MYCELVION_K05_K14_ADDRESS":             "https://k14:8443",
		"MYCELVION_K05_PROGRAM_PATHS":           "",
	})
	if aliases := companion.Networks["k05-index"].Aliases; len(aliases) != 1 || aliases[0] != "companion" {
		t.Errorf("the program finds its companion as %q", aliases)
	}
	if aliases := companion.Networks[platform].Aliases; len(aliases) != 0 {
		t.Errorf("the units find the companion as %q", aliases)
	}
	hasSettings(t, content.Services["k05-cache"], map[string]string{
		"MYCELVION_K05_PROGRAM_CALLERS":         "k05-index",
		"MYCELVION_K05_PROGRAM_PATHS":           "/intake=k05-cache-program:6001,/v1/traces=k05-cache-program:6002",
		"MYCELVION_K05_PROGRAM_REACHES":         "",
		"MYCELVION_K05_PROGRAM_OUTBOUND_LISTEN": "",
	})
	if variables := content.Services["k05-index-program"].Environment; len(variables) != 0 {
		t.Errorf("the program gets %v", variables)
	}
}

func TestEveryUnitReportsToTheCollector(t *testing.T) {
	content := composed(t, func(*installation.Installation) {})
	for name, each := range content.Services {
		_, inside := each.Networks[platform]
		// The readiness check is a program that a person starts and that ends with its report, no unit.
		if !inside || slices.Contains([]string{databaseName, eventsName, checker}, name) {
			continue
		}
		setting := "MYCELVION_" + strings.ToUpper(name[:3]) + "_K15_COLLECTOR_ADDRESS"
		hasSettings(t, each, map[string]string{setting: "https://k15-collector:8443"})
	}
	files := content.Services["k15-collector-program"].Volumes
	if len(files) != 1 || !files[0].ReadOnly || !strings.HasSuffix(files[0].Source, "files/k15-collector") {
		t.Errorf("the collector sees %+v", files)
	}
}

func TestInstancesKnowEachOther(t *testing.T) {
	content := composed(t, func(units *installation.Installation) {
		units.Units = append(units.Units, installation.Unit{Name: "k14-halt", Workload: "k14", Instances: 3,
			Volumes: []installation.Volume{{Setting: "LOG_DIR"}}})
	})
	second := content.Services["k14-2"]
	hasSettings(t, second, map[string]string{
		"MYCELVION_K14_INSTANCE":  "2",
		"MYCELVION_K14_FORM":      "first-start",
		"MYCELVION_K14_INSTANCES": "k14-1:8443,k14-2:8443,k14-3:8443",
		"MYCELVION_K14_LOG_DIR":   "/data/log_dir",

		"MYCELVION_K14_OBSERVATION_MINUTES": "1",
	})
	for _, each := range second.Volumes {
		if !strings.Contains(each.Source, "/k14-2") {
			t.Errorf("the second instance sees %s", each.Source)
		}
	}
	if aliases := second.Networks[platform].Aliases; len(aliases) != 1 || aliases[0] != "k14" {
		t.Errorf("the second instance answers for %q", aliases)
	}
	if components := content.Services["k22"].Environment["MYCELVION_K22_COMPONENTS"]; !strings.Contains(
		components, ",k14:3,") {
		t.Errorf("credentials for %s", components)
	}
}

func TestTheRegistryTakesWorkflows(t *testing.T) {
	registry := composed(t, func(*installation.Installation) {}).Services["k04"]
	hasSettings(t, registry, map[string]string{"MYCELVION_K04_KINDS": "agent,model,workflow"})
}

func TestUnitGetsWhatItsDescriptionSays(t *testing.T) {
	content := composed(t, func(units *installation.Installation) {
		for index := range units.Units {
			if units.Units[index].Workload == "k09-ingest" {
				units.Units[index].Configuration = "k09.configuration.v1"
			}
		}
	})
	ingest := content.Services["k09-ingest"]
	hasSettings(t, ingest, map[string]string{
		"MYCELVION_K09_INSTALLATION":       "test",
		"MYCELVION_K09_K22_ADDRESS":        "https://k22:8443",
		"MYCELVION_K09_K13_ADDRESS":        "https://k13:8443",
		"MYCELVION_K09_ISSUER":             "https://mycelvion.example.org",
		"MYCELVION_K09_EVENTS_ADDRESS":     "k18-nats:4222",
		"MYCELVION_K09_DATABASE_ADDRESS":   "k18-database:5432",
		"MYCELVION_K09_DATABASE_NAME":      "k09",
		"MYCELVION_K09_CONFIGURATION_FILE": "/run/configuration/configuration.json",
		"MYCELVION_K09_K11_ADDRESS":        "",
		"MYCELVION_K09_DATABASE_PASSWORD":  "",
	})
	for _, each := range ingest.Volumes {
		if !strings.HasSuffix(each.Source, "/k09-ingest") && !strings.HasSuffix(each.Source, "/database/k09") {
			t.Errorf("the unit sees %s", each.Source)
		}
	}
	// Both units of K09 work with the same tables.
	hasSettings(t, content.Services["k09"], map[string]string{"MYCELVION_K09_DATABASE_NAME": "k09"})
	hasSettings(t, content.Services["k02"], map[string]string{
		"MYCELVION_K02_ISSUER": "https://mycelvion.example.org",
	})
	if _, has := content.Services["k07"].Environment["MYCELVION_K07_DATABASE_NAME"]; has {
		t.Error("a unit without a database has settings for one")
	}
}

func TestAFurtherUnitOfAProgramKnowsItsPart(t *testing.T) {
	content := composed(t, func(*installation.Installation) {})
	first, further := content.Services["k02"], content.Services["k02-directory"]
	hasSettings(t, further, map[string]string{
		"MYCELVION_K02_UNIT":               "directory",
		"MYCELVION_K02_DATABASE_NAME":      "k02",
		"MYCELVION_K02_CONFIGURATION_FILE": "/run/configuration/configuration.json",
		"MYCELVION_K02_ISSUER":             "https://mycelvion.example.org",
	})
	hasSettings(t, first, map[string]string{"MYCELVION_K02_UNIT": "", "MYCELVION_K02_DATABASE_NAME": "k02"})
	if further.Image != first.Image {
		t.Errorf("the units run %s and %s", first.Image, further.Image)
	}
	password := volume{Type: "bind", Source: "/stand/database/k02", Target: "/run/database", ReadOnly: true}
	if !slices.Contains(first.Volumes, password) || !slices.Contains(further.Volumes, password) {
		t.Errorf("the units see %+v and %+v", first.Volumes, further.Volumes)
	}
}
