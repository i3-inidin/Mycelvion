package config_test

import (
	"fmt"
	"testing"

	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/config"
)

func TestKindsAreSwitchedOnByTheOperator(t *testing.T) {
	for given, want := range map[string]string{
		"": "[agent model]", "agent, tool,skill": "[agent tool skill]", "agent,robot": "", ",": "",
	} {
		reader := settings.New("k04", func(string) (string, bool) { return given, given != "" })
		kinds, err := config.Kinds(reader)
		if want == "" {
			if err == nil {
				t.Errorf("%q gives %v", given, kinds)
			}
			continue
		}
		if found := fmt.Sprint(kinds); err != nil || found != want {
			t.Errorf("%q gives %s, %v", given, found, err)
		}
	}
}
