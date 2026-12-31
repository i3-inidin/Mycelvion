// Tests of the patterns of an installation.

package masking

import (
	"errors"
	"regexp"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestAnAreaHasPatternsOfItsOwn(t *testing.T) {
	guard := Guard{
		Program: words{"Anna": "PERSON", "Anna-8": "PERSON"},
		Patterns: []Pattern{
			{Form: regexp.MustCompile(`\bC-[0-9]+\b`)},
			// These two also fit places where nothing stands.
			{Area: "works", Form: regexp.MustCompile(`(?i)\b[a-z]+-7|\b`)},
			{Area: "trade", Form: regexp.MustCompile(`[0-9]*`)},
		},
	}
	const text = "Anna is C-12, Ben-7 is not. Anna-8 is 5."
	for area, expected := range map[string]string{
		"works": "<PERSON> is <ID>, <ID> is not. <PERSON> is 5.",
		"trade": "<PERSON> is <ID>, Ben-<ID> is not. <PERSON> is <ID>.",
		"other": "<PERSON> is <ID>, Ben-7 is not. <PERSON> is 5.",
	} {
		mask, err := Of(t.Context(), guard.In(wire.Area(area)), []string{text}, false)
		if err != nil {
			t.Fatal(err)
		}
		if masked := mask.Text(text); masked != expected {
			t.Errorf("%s: %q", area, masked)
		}
	}
}

// What the program would have found is not known without it, so the patterns alone are no mask.
func TestPatternsAreNoMaskByThemselves(t *testing.T) {
	away := errors.New("away")
	for _, program := range []answers{{err: away}, {}} {
		guard := Guard{Program: program, Patterns: []Pattern{{Form: regexp.MustCompile("text")}}}
		if mask, err := Of(t.Context(), guard.In("works"), []string{"text"}, true); err == nil {
			t.Errorf("%+v gives %+v", program, mask)
		}
	}
}
