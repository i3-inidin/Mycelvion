package transport

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// configuration returns what Configuration makes for units that have no events of their own.
func configuration(t *testing.T, workloads ...string) string {
	t.Helper()
	units := make([]Unit, len(workloads))
	for index, workload := range workloads {
		units[index].Workload = workload
	}
	made, err := Configuration(Server{Installation: "test", Administrator: "k18-setup", Store: "/data"}, units)
	if err != nil {
		t.Fatal(err)
	}
	return string(made)
}

// marked returns the right of the administrator that stands for all rights in a configuration.
func marked(t *testing.T, configuration string) string {
	t.Helper()
	found := regexp.MustCompile(`"k18-setup\.rights\.[0-9a-f]{64}"`).FindString(configuration)
	if found == "" {
		t.Fatalf("the administrator has no such right in\n%s", configuration)
	}
	return "publish " + found
}

// Two servers with the same release have the same mark, wherever they keep their files.
func TestTheMarkStandsForTheReleaseAndNotForThePlace(t *testing.T) {
	here := Server{Installation: "test", Administrator: "k18-setup", Store: "/data"}
	there := Server{
		Installation: "test", Administrator: "k18-setup", Store: "/other", Certificate: "/a", Key: "/b", Anchor: "/c",
	}
	one, err := mark(here, nil)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := mark(there, nil); err != nil || other != one {
		t.Errorf("%s is not %s, %v", other, one, err)
	}
	there.Administrator = "k18-other"
	if other, err := mark(there, nil); err != nil || strings.HasSuffix(one, other[len(other)-64:]) {
		t.Errorf("another administrator has the same mark %s, %v", other, err)
	}
}

// difference is a configuration that somebody finds, and what Compare says about it.
type difference struct {
	found    string
	expected []string
}

// compared fails the test when Compare says something else about one of the configurations.
func compared(t *testing.T, wanted string, differences map[string]difference) {
	t.Helper()
	for name, each := range differences {
		if said, err := Compare([]byte(each.found), []byte(wanted)); err != nil || !slices.Equal(said, each.expected) {
			t.Errorf("%s: %q, %v", name, said, err)
		}
	}
}

func TestCompareNamesEveryDifference(t *testing.T) {
	wanted := configuration(t, "k03-decision", "k14-halt")
	fewer, more := configuration(t, "k14-halt"), configuration(t, "k03-decision", "k05-assistant", "k14-halt")
	other := func(found string) string {
		return "spiffe://test/k18-setup has other rights; missing: " + marked(t, wanted) + "; too much: " +
			marked(t, found)
	}
	compared(t, wanted, map[string]difference{
		"nothing":      {wanted, nil},
		"another form": {strings.ReplaceAll(wanted, "\n", ""), nil},
		"a unit is new": {
			fewer, []string{"spiffe://test/k03-decision is missing", other(fewer)},
		},
		"a unit has gone": {
			more, []string{"spiffe://test/k05-assistant has rights, but nobody needs them", other(more)},
		},
		"rights for all": {
			strings.Replace(wanted, `"users"`, `"default_permissions": {}, "users"`, 1),
			[]string{"the setting authorization is another one"},
		},
		"no certificates": {
			strings.Replace(wanted, `"verify_and_map": true`, `"verify_and_map": false`, 1),
			[]string{"the setting tls is another one"},
		},
		"one more setting": {
			strings.Replace(wanted, `"listen"`, `"http_port": 8222, "listen"`, 1),
			[]string{"the setting http_port does not belong there"},
		},
	})
}

func TestCompareNamesTheRightsThatDiffer(t *testing.T) {
	const (
		administrator = "spiffe://test/k18-setup has other rights; "
		unit          = "spiffe://test/k14-halt has other rights; "
		inbox         = `"_INBOX_k14-halt.>"`
	)
	wanted := configuration(t, "k14-halt")
	// The unit publishes nothing. The file says so in several lines.
	from := strings.Index(wanted, `"deny"`)
	if from < 0 {
		t.Fatalf("nothing is refused in\n%s", wanted)
	}
	nothing := wanted[from : from+strings.IndexByte(wanted[from:], ']')+1]
	compared(t, wanted, map[string]difference{
		"one more subject": {
			strings.Replace(wanted, inbox, inbox+`, "mycelvion.>"`, 1),
			[]string{unit + `too much: subscribe "mycelvion.>"`},
		},
		"another subject": {
			strings.Replace(wanted, inbox, `"mycelvion.k13.state"`, 1),
			[]string{unit + "missing: subscribe " + inbox + `; too much: subscribe "mycelvion.k13.state"`},
		},
		"an empty list, which is no limit": {
			strings.Replace(wanted, nothing, `"allow": []`, 1),
			[]string{unit + `missing: no publish ">"; too much: publish everything`},
		},
		"another form": {
			strings.Replace(wanted, `"deny"`, `"queue"`, 1),
			[]string{unit + `missing: no publish ">"; too much: publish in another form`},
		},
		"rights for answers": {
			strings.Replace(wanted, `"publish"`, `"allow_responses": true, "publish"`, 1),
			[]string{administrator + `too much: the permission "allow_responses"`},
		},
		"no permissions, and a field whose value nobody shows": {
			strings.Replace(wanted, `"permissions"`, `"account": "other", "permission"`, 1),
			[]string{administrator + `missing: publish "$JS.API.>", ` + marked(t, wanted) +
				`, subscribe "_INBOX_k18-setup.>"; too much: publish everything, subscribe everything, ` +
				`the field "account", the field "permission"`},
		},
	})
}

func TestCompareReadsOnlyWhatConfigurationMakes(t *testing.T) {
	wanted := configuration(t, "k14-halt")
	for name, found := range map[string]string{
		"nothing":             "",
		"another form":        "port: 4222",
		"no users":            `{"authorization": {}}`,
		"a list":              "[]",
		"a user twice":        `{"authorization": {"users": [{"user": "a"}, {"user": "a"}]}}`,
		"a user without name": `{"authorization": {"users": [{"permissions": {}}]}}`,
	} {
		if said, err := Compare([]byte(found), []byte(wanted)); err == nil {
			t.Errorf("%s: %q", name, said)
		}
	}
}
