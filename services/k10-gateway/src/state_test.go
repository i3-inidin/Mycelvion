// Tests of what the others learn about the state of the providers.

package main

import (
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// shown is what K15 sees of the instance.
type shown struct {
	State     string            `json:"state"`
	Providers map[string]string `json:"providers"`
}

// state asks for the state as K15 does.
func (s *stage) state() shown {
	s.t.Helper()
	var answer shown
	if _, code := s.as("k15", "").call("health", client.Input{}, &answer); code != "" {
		s.t.Fatal(code)
	}
	return answer
}

func TestAProviderThatFailsIsKnown(t *testing.T) {
	stage := start(t)
	stage.stock()
	if got := stage.state(); !reflect.DeepEqual(got, shown{"ready", map[string]string{}}) {
		t.Errorf("before the first call %+v", got)
	}
	stage.embed("internal", "vectors")
	if got := stage.state(); !reflect.DeepEqual(got, shown{"ready", map[string]string{"house": "closed"}}) {
		t.Errorf("after an answer %+v", got)
	}
	stage.outlet.fail("unavailable.provider_failed")
	for range 5 {
		if _, code := stage.embed("internal", "vectors"); code != "k10.unavailable.providers" {
			t.Errorf("without an answer: %q", code)
		}
	}
	// The breaker opens after the third failure, and the provider is left alone.
	if calls := len(stage.outlet.got()); calls != 4 {
		t.Errorf("%d calls", calls)
	}
	if got := stage.state(); !reflect.DeepEqual(got, shown{"degraded", map[string]string{"house": "open"}}) {
		t.Errorf("after the failures %+v", got)
	}
	const provider, model = "k10.provider.changed", "k10.model.changed"
	stage.expect(provider, provider, model, model, model, model, "k10.provider.state")
	for _, event := range stage.heard {
		if event.Type != "k10.provider.state" {
			continue
		}
		told := decode[map[string]string](t, event.Data)
		if !reflect.DeepEqual(told, map[string]string{"provider": "house", "state": "open"}) {
			t.Errorf("the others heard %v", told)
		}
	}
}
