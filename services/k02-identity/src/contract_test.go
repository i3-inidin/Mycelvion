// Tests of the operations other components call, over the network and with their certificates
// (contract k02.identity.v1).

package main

import (
	"net/url"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// facts is what K03 gets about a principal.
type facts struct {
	Principal wire.Pseudonym `json:"principal"`
	Kind      string         `json:"kind"`
	State     string         `json:"state"`
	Areas     []wire.Area    `json:"areas"`
	Groups    []string       `json:"groups"`
	Manager   wire.Pseudonym `json:"manager"`
	Before    wire.Timestamp `json:"revoked_before"`
}

// ask calls getFacts as a component and returns the code the caller gets.
func (s *stage) ask(workload string, principal wire.Pseudonym, query url.Values) (facts, string) {
	s.t.Helper()
	calls := s.Client(workload, tokens.Provider(s.unit.Address()), nil)
	var answer facts
	_, err := calls.Call(servicetest.Run(s.t), "getFacts", client.Input{
		Path: map[string]string{"principal": string(principal)}, Query: query,
	}, &answer)
	if err == nil {
		return answer, ""
	}
	if received, answered := client.Received(err); answered {
		return answer, received.Code
	}
	s.t.Fatal(err)
	return answer, ""
}

func TestK03GetsTheFactsAboutAPerson(t *testing.T) {
	stage := start(t)
	person := stage.observe(ada(true, "g-works", "g-other"))
	found, code := stage.ask("k03", person.Pseudonym, nil)
	if code != "" || found.Kind != "person" || found.State != "active" || !found.Before.IsZero() ||
		len(found.Areas) != 1 || found.Areas[0] != "works" || len(found.Groups) != 2 {
		t.Errorf("facts %+v, %s", found, code)
	}
	stage.observe(ada(false))
	found, code = stage.ask("k03", person.Pseudonym, nil)
	if code != "" || found.State != "suspended" || found.Before.IsZero() || len(found.Areas) != 0 {
		t.Errorf("facts after the end %+v, %s", found, code)
	}
	unknown := wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	if _, code := stage.ask("k03", unknown, nil); code != "k02.invalid.not_found" {
		t.Errorf("an unknown person gives %q", code)
	}
	if _, code := stage.ask("k05", person.Pseudonym, nil); code != "k02.forbidden.edge" {
		t.Errorf("k05 gets %q", code)
	}
	delegation := url.Values{"delegation": {string(wire.NewID())}}
	if _, code := stage.ask("k03", person.Pseudonym, delegation); code != "k02.unavailable.not_built" {
		t.Errorf("facts about a delegation give %q", code)
	}
}

func TestEveryVerifierLearnsWhatWasCutOff(t *testing.T) {
	stage := start(t)
	calls := stage.Client("k09", tokens.Provider(stage.unit.Address()), nil)
	list := func(since time.Time) (found []string, until time.Time) {
		t.Helper()
		var answer struct {
			Until   wire.Timestamp `json:"until"`
			Entries []struct {
				Kind   string         `json:"kind"`
				ID     string         `json:"id"`
				Before wire.Timestamp `json:"revoked_before"`
			} `json:"entries"`
		}
		query := url.Values{"since": {wire.At(since).String()}}
		_, err := calls.Call(servicetest.Run(t), "listRevocations", client.Input{Query: query}, &answer)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range answer.Entries {
			found = append(found, entry.Kind+" "+entry.ID)
		}
		return found, answer.Until.Time
	}
	person := stage.observe(ada(true))
	found, until := list(time.Now().Add(-6 * time.Minute))
	if len(found) != 0 || time.Since(until) > time.Minute || until.After(time.Now()) {
		t.Errorf("before: %v until %s", found, until)
	}
	stage.observe(ada(false))
	for range 2 {
		if found, until = list(until); len(found) != 1 || found[0] != "principal "+string(person.Pseudonym) {
			t.Errorf("after: %v until %s", found, until)
		}
	}
}
