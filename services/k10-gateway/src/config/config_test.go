// Tests of the settings.

package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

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
		path := filepath.Join(t.TempDir(), "configuration.json")
		if err := os.WriteFile(path, []byte(test.document), 0o600); err != nil {
			t.Fatal(err)
		}
		read, err := Read(config.New("k10", func(name string) (string, bool) {
			if name == "MYCELVION_K10_CONFIGURATION_FILE" {
				return path, true
			}
			return "https://example.org", true
		}))
		if (err != nil) != (test.expected == nil) {
			t.Errorf("%s: %v", test.document, err)
		}
		if err == nil && !slices.Equal(read.MaskingLanguages, test.expected) {
			t.Errorf("%s: %v", test.document, read.MaskingLanguages)
		}
	}
}
