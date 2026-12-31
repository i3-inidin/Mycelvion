package config

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

func TestJudges(t *testing.T) {
	for text, want := range map[string][]string{
		"":                      nil,
		"large-3":               {"large-3"},
		" large-3, vendor/x:2,": {"large-3", "vendor/x:2"},
	} {
		found, err := Judges(config.New("k08", func(string) (string, bool) { return text, text != "" }))
		if err != nil || !slices.Equal(found, want) {
			t.Errorf("%q: %v, %v", text, found, err)
		}
	}
	if found, err := Judges(config.New("k08", func(string) (string, bool) { return "two words", true })); err == nil {
		t.Errorf("a name that no model has: %v", found)
	}
}
