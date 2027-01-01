package definition_test

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/definition"
)

const (
	head = `{"description": "Answers", "instructions": "Answer.", "models": ["large-3"],
  "data_classes": ["internal"], "autonomy": "assist", "rule_of_two": ["sensitive_data"]`
	limits = `, "max_runtime": "PT15M", "max_steps": 12}`
)

func TestTheManifestOfAnAgentIsRead(t *testing.T) {
	found, err := definition.Read(jsontext.Value(head + limits))
	want := definition.Agent{
		Models: []string{"large-3"}, DataClasses: []string{"internal"}, RuleOfTwo: []string{"sensitive_data"},
		Instructions: "Answer.", MaxRuntime: wire.Duration(15 * time.Minute), MaxSteps: 12,
	}
	if err != nil || !reflect.DeepEqual(found, want) {
		t.Errorf("%+v, %v", found, err)
	}
}

func TestEverythingElseIsNone(t *testing.T) {
	for name, manifest := range map[string]string{
		"nothing":             `{}`,
		"an unknown member":   head + `, "colour": "green"}`,
		"all three marks":     head[:len(head)-1] + `, "untrusted_input", "external_effect"]}`,
		"an endless duration": head + `, "max_runtime": "PT99999999999S"}`,
	} {
		if _, err := definition.Read(jsontext.Value(manifest)); !errors.Is(err, definition.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
