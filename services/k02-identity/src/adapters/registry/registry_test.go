// Tests of the way to K04 with a stand-in that speaks its contract.

package registry_test

import (
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/registry/registrytest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

const works wire.Area = "works"

// stage is K04 with what K02 knows about it.
type stage struct {
	t     *testing.T
	k04   *registrytest.Registry
	known *registry.K04
}

// open starts K04 without any agent.
func open(t *testing.T) *stage {
	t.Helper()
	kernel := trusttest.New(t)
	k04 := registrytest.Start(t, kernel)
	calls := kernel.Client("k02", registry.Provider(k04.Address), nil)
	return &stage{t: t, k04: k04, known: registry.New(calls, servicetest.Catalogue(t, "k02"))}
}

// admit lets K04 admit a new agent and returns its entry.
func (s *stage) admit(limits map[string]any, says map[string]any) wire.ID {
	manifest := registrytest.Manifest()
	maps.Copy(manifest, says)
	entry := wire.NewID()
	s.k04.Admit(registrytest.Agent{Entry: entry, Area: works, Manifest: manifest, Limits: limits})
	return entry
}

// ask asks for an agent and returns the answer with the code of the error.
func (s *stage) ask(entry wire.ID, area wire.Area) (agents.Admission, string) {
	s.t.Helper()
	found, err := s.known.Of(servicetest.Run(s.t), entry, area)
	if err == nil {
		return found, ""
	}
	failure, known := problem.As(err)
	if !known {
		s.t.Fatal(err)
	}
	return found, failure.Code
}

func TestWhatTheRegistryAdmits(t *testing.T) {
	stage := open(t)
	limited := map[string]any{"autonomy_ceiling": "supervised", "max_runtime": "PT2H"}
	for name, test := range map[string]struct {
		entry    wire.ID
		area     wire.Area
		expected agents.Admission
	}{
		"an agent for people": {stage.admit(limited, nil), works,
			agents.Admission{Admitted: true, Ceiling: agents.Supervised, MaxRuntime: wire.Duration(2 * time.Hour)}},
		"an organisational agent": {
			stage.admit(map[string]any{"autonomy_ceiling": "assist"}, map[string]any{"organisational": true}), works,
			agents.Admission{Admitted: true, Ceiling: agents.Assist, Organisational: true}},
		"no autonomy named": {stage.admit(map[string]any{}, nil), works, agents.Admission{Admitted: true}},
		"another area":      {stage.admit(limited, nil), "trade", agents.Admission{}},
		"an unknown entry":  {wire.NewID(), works, agents.Admission{}},
	} {
		if found, code := stage.ask(test.entry, test.area); code != "" || found != test.expected {
			t.Errorf("%s: %+v, %s", name, found, code)
		}
	}
}

func TestAnAnswerIsUsedForAMinute(t *testing.T) {
	stage := open(t)
	entry := stage.admit(map[string]any{"autonomy_ceiling": "assist"}, nil)
	for range 3 {
		if found, code := stage.ask(entry, works); code != "" || !found.Admitted {
			t.Errorf("%+v, %s", found, code)
		}
	}
	if asked := stage.k04.Asked(); asked != 2 {
		t.Errorf("K04 was asked %d times, for the admission and for the manifest", asked)
	}
}

func TestAnAdmissionCountsAtOnce(t *testing.T) {
	stage := open(t)
	entry := wire.NewID()
	if found, code := stage.ask(entry, works); code != "" || found.Admitted {
		t.Errorf("before: %+v, %s", found, code)
	}
	stage.k04.Admit(registrytest.Agent{
		Entry: entry, Area: works, Manifest: registrytest.Manifest(), Limits: map[string]any{},
	})
	if found, code := stage.ask(entry, works); code != "" || !found.Admitted {
		t.Errorf("after: %+v, %s", found, code)
	}
}

func TestAnotherManifestThanTheAdmittedOneIsRefused(t *testing.T) {
	stage := open(t)
	entry := stage.admit(map[string]any{"autonomy_ceiling": "assist"}, nil)
	stage.k04.Swap(map[string]any{"organisational": true})
	if found, code := stage.ask(entry, works); code != "k02.internal.bad_response" {
		t.Errorf("%+v, %s", found, code)
	}
}

func TestWithoutTheRegistryNothingIsAdmitted(t *testing.T) {
	stage := open(t)
	entry := stage.admit(map[string]any{"autonomy_ceiling": "assist"}, nil)
	stage.k04.Fail("halted.provider")
	if found, code := stage.ask(entry, works); code != "k02.halted.provider" || found.Admitted {
		t.Errorf("%+v, %s", found, code)
	}
	stage.k04.Fail("")
	if found, code := stage.ask(entry, works); code != "" || !found.Admitted {
		t.Errorf("a failure is kept: %+v, %s", found, code)
	}
}
