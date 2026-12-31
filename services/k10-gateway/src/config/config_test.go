// Tests of the settings.

package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// read reads the settings of an operator who has written a document.
func read(t *testing.T, document string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "configuration.json")
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	return Read(config.New("k10", func(name string) (string, bool) {
		if name == "MYCELVION_K10_CONFIGURATION_FILE" {
			return path, true
		}
		return "https://example.org", true
	}))
}

func TestTheLanguagesOfTheTexts(t *testing.T) {
	for _, test := range []struct {
		document string
		expected []string
	}{
		{`{}`, []string{"de", "en"}}, {`{"masking":{}}`, []string{"de", "en"}},
		{`{"masking":{"languages":["et","en"]}}`, []string{"et", "en"}},
		{`{"masking":{"languages":[]}}`, nil}, {`{"masking":{"languages":["english"]}}`, nil},
		{`{"masking":{"languages":["en","en"]}}`, nil}, {`{"languages":["en"]}`, nil}, {``, nil},
	} {
		read, err := read(t, test.document)
		if (err != nil) != (test.expected == nil) {
			t.Errorf("%s: %v", test.document, err)
		}
		if err == nil && !slices.Equal(read.MaskingLanguages, test.expected) {
			t.Errorf("%s: %v", test.document, read.MaskingLanguages)
		}
	}
}

func TestThePatternsOfTheOperator(t *testing.T) {
	read, err := read(t, `{"masking":{"patterns":[{"name":"customer number","pattern":"C-[0-9]+"},
		{"name":"case number","area":"works","pattern":"(?i)r-[0-9]+"}]}}`)
	if err != nil || len(read.MaskingPatterns) != 2 {
		t.Fatalf("%+v, %v", read.MaskingPatterns, err)
	}
	everywhere, works := read.MaskingPatterns[0], read.MaskingPatterns[1]
	if everywhere.Area != "" || !everywhere.Form.MatchString("C-1") || works.Area != "works" ||
		!works.Form.MatchString("R-1") {
		t.Errorf("%+v", read.MaskingPatterns)
	}
}

// A unit that leaves out a pattern lets personal data go, so it does not start with one that is wrong.
func TestAWrongPatternStopsTheStart(t *testing.T) {
	for _, test := range []struct{ pattern, reason string }{
		{`{"name":"case number","pattern":"R-(?=[0-9])"}`, `the pattern "case number"`},
		{`{"name":"case number","pattern":""}`, "pattern"},
		{`{"pattern":"R-[0-9]"}`, "name"},
		{`{"name":"case number","area":"A B","pattern":"R-"}`, "area"},
		{`{"name":"case number","areas":["a"],"pattern":"R-"}`, "unknown fields"},
	} {
		_, err := read(t, `{"masking":{"patterns":[`+test.pattern+`]}}`)
		if err == nil || !strings.Contains(err.Error(), test.reason) {
			t.Errorf("%s: %v", test.pattern, err)
		}
	}
}
