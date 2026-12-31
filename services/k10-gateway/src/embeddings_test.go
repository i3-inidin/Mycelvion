// Tests of the calls for vectors, from the caller to the unit that calls the providers and back.

package main

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// vectors is the answer for some texts.
type vectors struct {
	Model      string           `json:"model"`
	Provider   string           `json:"provider"`
	Dimensions int              `json:"dimensions"`
	Vectors    [][]float32      `json:"vectors"`
	Usage      calls.Usage      `json:"usage"`
	Evidence   wire.EvidenceRef `json:"evidence"`
}

// embed asks for the vectors of two texts as K09 does for the employee, and returns them or the code of
// the refusal.
func (s *stage) embed(class, model string) (*vectors, string) {
	s.t.Helper()
	body := map[string]any{"inputs": []string{"a", "longer"}, "data_class": class}
	if model != "" {
		body["model"] = model
	}
	var answer vectors
	if _, code := s.as("k09", employee).call("embed", client.Input{Body: body}, &answer); code != "" {
		return nil, code
	}
	return &answer, ""
}

// called returns the entries about what became of calls to models.
func (s *stage) called() []calls.Entry {
	s.t.Helper()
	return slices.DeleteFunc(fieldsOf[calls.Entry](s, "f.model"), func(entry calls.Entry) bool {
		return entry.Result == "sent"
	})
}

// only returns the two entries about the only call to a model: that before it, and that about its end.
func (s *stage) only() (before, end trusttest.Entry) {
	s.t.Helper()
	written := s.Chain.Entries("f.model")
	if len(written) != 2 {
		s.t.Fatalf("%d entries about one call: %+v", len(written), written)
	}
	return written[0], written[1]
}

func TestTextsBecomeVectors(t *testing.T) {
	stage := start(t)
	stage.stock()
	answer, code := stage.embed("internal", "vectors")
	if code != "" {
		t.Fatal(code)
	}
	_, entry := stage.only()
	usage := calls.Usage{Input: 1_000, Cents: 0.3}
	expected := &vectors{
		"vectors", "house", 2, [][]float32{{1, 0.5}, {6, 0.5}}, usage, answer.Evidence,
	}
	if !reflect.DeepEqual(answer, expected) || answer.Evidence.Sequence == 0 {
		t.Errorf("answer %+v", answer)
	}
	fields := decode[calls.Entry](t, entry.Fields)
	cost := 0.3
	if entry.Principal != employee || !reflect.DeepEqual(fields, calls.Entry{
		Model: "vectors", Provider: "house", Task: "embed", DataClass: "internal", Rules: "works@0",
		Result: "complete", RefersTo: fields.RefersTo, TokensIn: 1_000, Cents: &cost, Prompt: fields.Prompt,
	}) || fields.Prompt == "" || fields.RefersTo == "" {
		t.Errorf("entry %+v, %+v", entry, fields)
	}
	// The adapter learns where the texts go, and not who asks or why.
	got := stage.outlet.got()
	if len(got) != 1 || got[0].Target.Program != "k10-vllm" || got[0].Target.Model != "vectors" ||
		got[0].purpose != "system.model-call" || got[0].person {
		t.Errorf("the adapter got %+v", got)
	}
	booked := booking{
		State: "committed", Reserved: 0.0009, Spent: 0.3, Task: "embed", Model: "vectors", Input: 1_000,
		person: employee, purpose: "operations",
	}
	if got := stage.purse.only(); got != booked {
		t.Errorf("K16 has %+v", got)
	}
}

// I-03: the chain knows what a model gets before the model has it.
func TestTheChainHasACallBeforeTheModel(t *testing.T) {
	stage := start(t)
	stage.stock()
	var written []trusttest.Entry
	stage.outlet.meanwhile(func() { written = stage.Chain.Entries("f.model") })
	if _, code := stage.embed("internal", "vectors"); code != "" || len(written) != 1 {
		t.Fatalf("%q, while the model works there is %+v", code, written)
	}
	texts, err := wire.Canonical([]string{"a", "longer"})
	if err != nil {
		t.Fatal(err)
	}
	before, end := decode[calls.Entry](t, written[0].Fields), stage.called()[0]
	if written[0].Principal != employee || !reflect.DeepEqual(before, calls.Entry{
		Model: "vectors", Provider: "house", Task: "embed", DataClass: "internal", Rules: "works@0",
		Result: "sent", Prompt: end.Prompt, Sent: wire.SHA256(texts),
	}) {
		t.Errorf("before the call %+v, %+v", written[0], before)
	}
}

// I-19: what a provider may not have never reaches it, whatever the caller asks for.
func TestAProviderGetsNothingItMayNotHave(t *testing.T) {
	stage := start(t)
	stage.stock()
	for _, class := range []string{"public", "internal", "confidential", "restricted", "personal-special"} {
		before := len(stage.outlet.got())
		_, code := stage.embed(class, "vectors")
		allowed := slices.Contains([]string{"internal", "confidential", "restricted"}, class)
		if reached := len(stage.outlet.got()) > before; reached != allowed || (code == "") != allowed {
			t.Errorf("%s: reached the adapter %t, %q", class, reached, code)
		}
		if !allowed && code != "k10.forbidden.no_model" {
			t.Errorf("%s: %q", class, code)
		}
	}
	// K03 has the last word also when catalogue and registry agree.
	stage.Rules.Allow(func(trusttest.Asked) bool { return false })
	if _, code := stage.embed("internal", "vectors"); code != "k10.forbidden.no_model" {
		t.Errorf("K03 denies: %q", code)
	}
	entries := stage.called()
	if last := entries[len(entries)-1]; last.Result != "refused" || last.Provider != "" ||
		!slices.Equal(last.LeftOut, []string{"denied:vectors"}) {
		t.Errorf("entry %+v", last)
	}
}

func TestWithoutAMeasurementOnlyANamedModelIsUsed(t *testing.T) {
	stage := start(t)
	stage.stock()
	if _, code := stage.embed("internal", ""); code != "k10.forbidden.no_model" {
		t.Errorf("no model is measured: %q", code)
	}
	if _, code := stage.embed("internal", "gone"); code != "k10.forbidden.no_model" {
		t.Errorf("a model that nobody knows: %q", code)
	}
	if left := stage.called()[1].LeftOut; !slices.Equal(left, []string{"unknown:gone"}) {
		t.Errorf("left out %v", left)
	}
}

// Without one of its neighbours the gateway gives no answer and says why, as the catalogue of errors has
// it.
func TestCallsWithoutTheNeighbours(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.purse.fail("halted.provider")
	if _, code := stage.embed("internal", "vectors"); code != "k10.halted.provider" || len(stage.outlet.got()) != 0 {
		t.Errorf("without K16: %q", code)
	}
	stage.purse.fail("")
	stage.Chain.Fail("halted.provider")
	if _, code := stage.embed("internal", "vectors"); code != "k10.halted.evidence" || len(stage.outlet.got()) != 0 {
		t.Errorf("without K13: %q, the adapter got %+v", code, stage.outlet.got())
	}
	stage.Chain.Fail("")
	if state := stage.purse.only(); state.State != "released" {
		t.Errorf("nothing has left, but K16 has %+v", state)
	}
	stage.outlet.fail("unavailable.provider_failed")
	if _, code := stage.embed("internal", "vectors"); code != "k10.unavailable.providers" {
		t.Errorf("the provider fails: %q", code)
	}
	if last := stage.called()[0]; last.Result != "failed" || last.Reason != "unavailable.provider_failed" {
		t.Errorf("entry %+v", last)
	}
	stage.outlet.fail("")
	stage.purse.grant(0)
	if _, code := stage.embed("internal", "vectors"); code != "k10.forbidden.budget" {
		t.Errorf("without a budget: %q", code)
	}
}

func TestAHaltEndsACallToAModel(t *testing.T) {
	stage := start(t)
	stage.stock()
	ended := stage.outlet.silence()
	go func() {
		for len(stage.outlet.got()) == 0 && t.Context().Err() == nil {
			time.Sleep(10 * time.Millisecond)
		}
		stage.Halts.Set(halt.Halt{Scope: halt.Installation})
	}()
	if _, code := stage.embed("internal", "vectors"); code != "k10.halted.halt" {
		t.Errorf("ends with %q", code)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the call to the provider ends with %v", err)
		}
	case <-time.After(patience):
		t.Error("the provider still works")
	}
	if last := stage.called()[0]; last.Result != "stopped" || last.Reason != "halted.halt" {
		t.Errorf("entry %+v", last)
	}
	if state := stage.purse.only(); state.State != "released" {
		t.Errorf("K16 has %+v", state)
	}
}
