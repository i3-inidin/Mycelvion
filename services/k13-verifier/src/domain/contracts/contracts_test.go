// Tests of the versions of evidence types, with a part of the catalogue made for them.

package contracts

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/auditpackage"
)

// An entry stays for years, and its type goes on changing. It is checked against the version that it names.
func TestAnEntryIsCheckedAgainstItsOwnVersion(t *testing.T) {
	known, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	released := `{"released":[{"type":"k05.old","version":1,"writers":["k05"],"fields":"first","persons":"first"},
		{"type":"k05.old","version":2,"writers":["k05","k06"],"fields":"second"}],
		"schemas":{"$defs":{
			"first":{"type":"object","properties":{"step":{"type":"number"}},"additionalProperties":false},
			"second":{"type":"object","maxProperties":0}}}}`
	if _, err := known.add([]byte(released)); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		writer         string
		version        int
		fields         string
		isKnown, isFit bool
	}{
		"the first version":              {"k05", 1, `{"step":1}`, true, true},
		"its writer came later":          {"k06", 1, `{}`, true, false},
		"the second version":             {"k06", 2, `{}`, true, true},
		"with fields of the first one":   {"k05", 2, `{"step":1}`, true, false},
		"a version of a later release":   {"k05", 3, `{}`, false, false},
		"a version that nobody can have": {"k05", 0, `{}`, false, false},
	} {
		entry := auditpackage.Entry{
			Type: "k05.old", Version: test.version,
			Source: "spiffe://example/" + test.writer, Fields: []byte(test.fields),
		}
		err := known.CheckEntry(entry, "example")
		if (err == nil) != test.isFit || errors.Is(err, ErrUnknown) == test.isKnown {
			t.Errorf("%s: %v", name, err)
		}
		if can := known.MayHavePersonalParts(entry); can != (test.version != 2) {
			t.Errorf("%s: personal parts are possible: %t", name, can)
		}
	}
}
