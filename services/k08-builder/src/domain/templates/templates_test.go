package templates_test

import (
	"encoding/json/v2"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/templates"
)

// open finds the name of a need that nobody has replaced.
var open = regexp.MustCompile(`\{[a-z][a-z0-9-]*\}`)

// named returns names of an installation for the needs of a template, and what the definition has to name then.
func named(template templates.Summary) (names map[string]string, tools, spaces []string) {
	names = map[string]string{}
	for _, need := range template.Needs {
		name := "of-works/" + need.Name
		names[need.Name] = name
		if need.Kind == "tool" {
			tools = append(tools, name)
			continue
		}
		spaces = append(spaces, name)
	}
	return names, tools, spaces
}

// TestATemplateLacksOnlyTheModels checks every template as a draft that somebody has just begun with it.
func TestATemplateLacksOnlyTheModels(t *testing.T) {
	all := templates.All()
	if len(all) == 0 {
		t.Fatal("no templates")
	}
	for _, template := range all {
		t.Run(template.ID, func(t *testing.T) {
			names, tools, spaces := named(template)
			manifest, tests, err := templates.Begin(template.ID, names)
			if err != nil {
				t.Fatal(err)
			}
			if problems := definition.Problems(manifest); !slices.Equal(problems, []string{"lacks models"}) {
				t.Errorf("problems %q", problems)
			}
			defined := definition.Known(manifest)
			if !slices.Equal(defined.Tools, tools) || !slices.Equal(defined.KnowledgeSpaces, spaces) {
				t.Errorf("the definition names %q and %q", defined.Tools, defined.KnowledgeSpaces)
			}
			covered := suites.Cover(defined, tests.Cases, suites.Facts{})
			if len(covered.Missing)+len(covered.Warnings) != 0 || len(tests.Cases) != template.Cases {
				t.Errorf("%d cases without %+v, %+v", len(tests.Cases), covered.Missing, covered.Warnings)
			}
			if err := suites.Verify(slices.Concat(suites.Baseline(defined), tests.Cases)); err != nil {
				t.Error(err)
			}
			for _, each := range tests.Cases {
				if each.Origin != suites.Template || each.Description == "" {
					t.Errorf("case %s of origin %s: %q", each.ID, each.Origin, each.Description)
				}
			}
			text, err := json.Marshal(tests)
			if left := open.FindAllString(string(manifest)+string(text), -1); err != nil || len(left) != 0 {
				t.Errorf("without a name are %q, %v", left, err)
			}
		})
	}
}

func TestATemplateBeginsOnlyWithEveryName(t *testing.T) {
	for name, each := range map[string]struct {
		id     string
		names  map[string]string
		detail string
	}{
		"a template that nobody knows": {"poetry", nil, "there is none"},
		"without a name":               {"research", nil, "needs one for library"},
		"with a name for something else": {
			"research", map[string]string{"library": "handbook", "mail": "mailbox"}, "more than the template needs",
		},
	} {
		var refused *refusal.Refusal
		_, _, err := templates.Begin(each.id, each.names)
		if !errors.As(err, &refused) || refused.Reason != refusal.InvalidRequest ||
			!strings.Contains(refused.Detail, each.detail) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
