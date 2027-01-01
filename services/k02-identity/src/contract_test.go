// Tests of the operations other components call, over the network and with their certificates
// (contract k02.identity.v1).

package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// disturbed reports whether the refusal of an operation says that something in the unit or around it does not
// work.
func disturbed(operation string, refusal *problem.Problem) bool {
	switch refusal.Class {
	case problem.Halted, problem.Internal:
		return true
	case problem.Unavailable:
		return !refusal.HasReason("unavailable.not_built")
	}
	// The shortest request to begin a sign-in names a client that no component is.
	wrongClient := operation == "pushAuthorization" && refusal.HasReason("forbidden.identity")
	return refusal.HasReason("forbidden.edge") || refusal.HasReason("invalid.context") ||
		refusal.HasReason("forbidden.identity") && !wrongClient
}

func TestEveryOperationHasAnAnswerForTheShortestRequest(t *testing.T) {
	stage := start(t)
	person, called := stage.somebody("ada"), map[string]bool{}
	for number := range 21 {
		name := fmt.Sprintf("k%02d", number+1)
		calls := stage.Client(name, tokens.Provider(stage.unit.Address()), stage.source(name))
		ctx, cancel := callctx.With(t.Context(), stage.called(person.id, name))
		defer cancel()
		for _, operation := range api.Identity.Operations() {
			if !operation.AllowsCaller(name) {
				continue
			}
			called[operation.ID] = true
			refusal, err := trial.Call(ctx, calls, operation)
			if err != nil || refusal != nil && disturbed(operation.ID, refusal) {
				t.Errorf("%s as %s: %v, %v", operation.ID, name, refusal, err)
			}
		}
	}
	for _, operation := range api.Identity.Operations() {
		if !called[operation.ID] {
			t.Errorf("no component may call %s", operation.ID)
		}
	}
}

// facts is what K03 gets about a principal.
type facts struct {
	Principal wire.Pseudonym `json:"principal"`
	Kind      string         `json:"kind"`
	State     string         `json:"state"`
	Areas     []wire.Area    `json:"areas"`
	Groups    []string       `json:"groups"`
	Roles     []role         `json:"roles"`
	Manager   wire.Pseudonym `json:"manager"`
	Before    wire.Timestamp `json:"revoked_before"`
	// Delegation is there when it belongs to the principal.
	Delegation *struct {
		ID    wire.ID `json:"id"`
		State string  `json:"state"`
	} `json:"delegation"`
}

// role is a role of a person in an area.
type role struct {
	Role string `json:"role"`
	Area string `json:"area"`
}

// ask calls getFacts as a component and returns the code the caller gets.
func (s *stage) ask(workload string, principal wire.Pseudonym, query url.Values) (facts, string) {
	s.t.Helper()
	var answer facts
	failure := s.call(servicetest.Run(s.t), workload, "getFacts", client.Input{
		Path: map[string]string{"principal": string(principal)}, Query: query,
	}, &answer)
	return answer, failure
}

func TestTheFactsAboutAPerson(t *testing.T) {
	stage := start(t)
	person := stage.observe(ada(true, "g-works", "g-other"))
	for _, component := range []string{"k03", "k10", "k12", "k16", "k17"} {
		found, code := stage.ask(component, person.Pseudonym, nil)
		if code != "" || found.Kind != "person" || found.State != "active" || !found.Before.IsZero() ||
			fmt.Sprint(found.Areas, found.Groups) != "[works] [g-other g-works]" {
			t.Errorf("%s gets the facts %+v, %s", component, found, code)
		}
	}
	stage.observe(ada(false))
	found, code := stage.ask("k03", person.Pseudonym, nil)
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
	id := string(wire.NewID())
	for part, value := range map[string]string{
		"step": id + "/1", "runtime": id, "requester": "x-01h2xcejqtf2nbrexx3vqjhp41",
	} {
		_, code := stage.ask("k03", person.Pseudonym, url.Values{part: {value}})
		if code != "k02.unavailable.not_built" {
			t.Errorf("facts about a %s give %q", part, code)
		}
	}
}

func TestTheFactsNameTheRolesOfAPerson(t *testing.T) {
	stage := start(t)
	for _, test := range []struct{ groups, expected, listed string }{
		{"g-admins g-works", "[{policy-admins works}]", "[g-admins g-works policy-admins]"},
		{"g-admins g-audit g-trade g-works", "[{auditors trade} {auditors works} {policy-admins works}]",
			"[auditors g-admins g-audit g-trade g-works]"},
		{"auditors g-works", "[]", "[g-works]"},
	} {
		person := stage.observe(ada(true, strings.Fields(test.groups)...))
		found, code := stage.ask("k03", person.Pseudonym, nil)
		if code != "" || fmt.Sprint(found.Roles) != test.expected || fmt.Sprint(found.Groups) != test.listed {
			t.Errorf("%s: roles %v, groups %v, %s", test.groups, found.Roles, found.Groups, code)
		}
	}
}

func TestK09FindsThePeopleThatASourceNames(t *testing.T) {
	stage := start(t)
	first := stage.observe(ada(true, "g-works"))
	second := stage.observe(directory.Observation{
		Subject: directory.Subject{Issuer: issuer, ID: "4b2a"}, Source: directory.SCIM,
		Names: directory.Names{Display: "Grace Example", User: "grace"},
	})
	ask := func(component, idm string, subjects ...string) (string, string) {
		t.Helper()
		var answer struct {
			People []struct {
				Subject string `json:"subject"`
				Person  string `json:"person"`
			} `json:"people"`
		}
		failure := stage.call(servicetest.Run(t), component, "resolvePeople", client.Input{
			Body: map[string]any{"idm": idm, "subjects": subjects},
		}, &answer)
		return fmt.Sprint(answer.People), failure
	}
	want := fmt.Sprintf("[{4b2a %s} {7f1c %s}]", second.Pseudonym, first.Pseudonym)
	if people, code := ask("k09", "staff", "4b2a", "nobody", "7f1c"); code != "" || people != want {
		t.Errorf("found %s, %s", people, code)
	}
	if people, code := ask("k09", "staff", "ada", "ada@example.org", "7F1C"); code != "" || people != "[]" {
		t.Errorf("somebody is found by something else than their subject: %s, %s", people, code)
	}
	if _, code := ask("k09", "partners", "7f1c"); code != "k02.invalid.not_found" {
		t.Errorf("a connection that does not exist gives %q", code)
	}
	if _, code := ask("k03", "staff", "7f1c"); code != "k02.forbidden.edge" {
		t.Errorf("k03 gets %q", code)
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
