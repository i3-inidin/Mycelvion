// Tests of the way of personal data: it does not leave the installation, and comes back in the answer.

package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// clean checks that the adapter has got none of the canaries, wherever they could be.
func (s *stage) clean() {
	s.t.Helper()
	for _, call := range s.outlet.got() {
		text, err := wire.Canonical(call)
		if err != nil {
			s.t.Fatal(err)
		}
		for canary := range canaries {
			if strings.Contains(string(text), canary) {
				s.t.Errorf("%s left the installation in %s", canary, text)
			}
		}
	}
}

func TestPersonalDataStaysInTheInstallation(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.outlet.repeat()
	body := func(model string) object {
		return question("internal", object{
			"routing": "fixed:" + model, "messages": []object{{"role": "user", "content": letter}},
			"context": []object{{"text": letter, "passage": wire.NewID()}},
		})
	}
	answer, code := stage.ask(body("large"))
	if code != "" || !answer.Masked || answer.Output[0].Content != "You "+letter {
		t.Fatalf("%q, answer %+v", code, answer)
	}
	if entry := stage.called()[0]; !entry.Masked {
		t.Errorf("entry %+v", entry)
	}
	got := stage.outlet.got()[0].Messages
	if got[len(got)-1].Content != hidden {
		t.Errorf("the model got %+v", got)
	}
	told, text := stage.listen(t.Context(), body("large"), nil), ""
	for _, part := range told.parts {
		text += decode[struct {
			Text string `json:"text"`
		}](t, []byte(strings.TrimPrefix(part, "delta "))).Text
	}
	if told.end == nil || !told.end.Masked || text != "You "+letter {
		t.Errorf("the stream has %q and ends with %+v", text, told.end)
	}
	stage.clean()
	// A model that may have personal data gets it as it is, and nobody looks for it.
	seen := stage.analyst.texts()
	answer, code = stage.ask(body("home"))
	if code != "" || answer.Masked || answer.Output[0].Content != "You "+letter || stage.analyst.texts() != seen {
		t.Errorf("%q, answer at home %+v", code, answer)
	}
}

// The operator says what the program cannot know, and in which area it counts.
func TestAnAreaHidesItsOwnNumbers(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.outlet.repeat()
	const text = "Customer C-204711 asks about the case R-1234."
	answer, code := stage.ask(question("internal", object{
		"routing": "fixed:large", "messages": []object{{"role": "user", "content": text}},
	}))
	if code != "" || !answer.Masked || answer.Output[0].Content != "You "+text {
		t.Fatalf("%q, answer %+v", code, answer)
	}
	got := stage.outlet.got()[0].Messages
	if last := got[len(got)-1].Content; last != "Customer <ID_1> asks about the case R-1234." {
		t.Errorf("the model got %q", last)
	}
}

func TestVectorsHaveNoPersonalData(t *testing.T) {
	stage := start(t)
	stage.stock()
	remote := model("remote", "example")
	remote.Capabilities = []string{"embedding"}
	stage.as("k01", administrator).add(nil, []catalogue.Model{remote})
	stage.registry.admit("remote", "internal")
	body := object{"inputs": []string{letter, "Nobody."}, "data_class": "internal", "model": "remote"}
	if _, code := stage.as("k09", employee).call("embed", client.Input{Body: body}, nil); code != "" {
		t.Fatal(code)
	}
	expected := []string{strings.ReplaceAll(hidden, "_1>", ">"), "Nobody."}
	if got := stage.outlet.got()[0].Inputs; !slices.Equal(got, expected) || !stage.called()[0].Masked {
		t.Errorf("the model got %q, entry %+v", got, stage.called()[0])
	}
}

// A mask that is missing is no reason to send a text as it is (K10 LLD 7).
func TestWithoutTheMaskNothingLeaves(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.analyst.leave(true)
	away := object{"routing": "fixed:large"}
	if _, code := stage.ask(question("internal", away)); code != "k10.unavailable.masking" {
		t.Errorf("refused with %q", code)
	}
	entry := stage.called()[0]
	if entry.Result != "refused" || !reflect.DeepEqual(entry.LeftOut, []string{"masking:large"}) {
		t.Errorf("entry %+v", entry)
	}
	if got := stage.outlet.got(); len(got) != 0 {
		t.Errorf("the adapter got %+v", got)
	}
	if notices := stage.unit.Report().Notices; !slices.ContainsFunc(notices, func(notice string) bool {
		return strings.HasPrefix(notice, "masking")
	}) {
		t.Errorf("the health report has %q", notices)
	}
	if answer, code := stage.ask(question("internal", nil)); code != "" || answer.Model != "home" {
		t.Errorf("the model at home: %q, %+v", code, answer)
	}
	stage.analyst.leave(false)
	if answer, code := stage.ask(question("internal", away)); code != "" || !answer.Masked {
		t.Errorf("when the program works again: %q, %+v", code, answer)
	}
}
