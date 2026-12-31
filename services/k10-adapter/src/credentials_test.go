// Credentials: without one that fits nobody is called, and a new one of K18 is used at once. The tests of
// go-secrets have the rest.

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets/secretstest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

func TestWithoutACredentialNobodyIsCalled(t *testing.T) {
	s := start(t, nil)
	s.vault.Set("secret/k10-adapter/broken", "two\nlines")
	for _, each := range []struct{ name, failure, code string }{
		{"unknown", "", "k10.unavailable.credential"},
		{"broken", "", "k10.unavailable.credential"},
		{"unreachable", "halted.evidence", "k10.halted.keys"},
	} {
		s.vault.Fail(each.failure)
		call := s.question("some-model", "Hello")
		target := s.target("some-model")
		target["credential_ref"] = "secret/k10-adapter/" + each.name
		call["target"] = target
		if got := s.ask(s.run(), call, nil); got.code() != each.code {
			t.Errorf("%s: %q, expected %q", each.name, got.code(), each.code)
		}
	}
	if len(s.provider.Questions()) != 0 {
		t.Error("the provider was called")
	}
}

// The provider has a new credential. Until K18 has it too, every call is refused.
func TestARotatedCredential(t *testing.T) {
	s := prepare(t)
	carrier := eventstest.Start(t, s.Installation, secretstest.Publisher,
		transport.Unit{Workload: "k10-adapter", Watches: []transport.Follow{secrets.Watched}})
	s.vault.Announce(carrier)
	s.begin(carrier.Settings())
	s.unit.Log.Attribute(t, "event transport connected", "")
	ask := func() string { return s.ask(s.run(), s.question("some-model", "Hello"), nil).code() }
	if first, second := ask(), ask(); first+second != "" || s.vault.Reads() != 1 {
		t.Fatalf("%q and %q after %d questions to K18", first, second, s.vault.Reads())
	}
	s.provider.Accept("second")
	for range 3 {
		if code := ask(); code != "k10.unavailable.credential" {
			t.Errorf("a credential that is not valid any more gives %q", code)
		}
	}
	s.vault.Set(mainRef, "second")
	for end := time.Now().Add(patience); ask() != ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the new value is not used")
		}
	}
	if s.vault.Reads() != 2 {
		t.Errorf("K18 was asked %d times", s.vault.Reads())
	}
}

func TestVectors(t *testing.T) {
	s := start(t, nil)
	ask := func(model string, inputs ...string) (got calls.Vectors, err error) {
		body := map[string]any{"target": s.target(model), "inputs": inputs}
		_, err = s.gateway.Call(s.run(), "embedAt", client.Input{Body: body}, &got)
		return got, err
	}
	got, err := ask("some-model", "one", "two words", "and three words")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Vectors) != 3 || got.Vectors[1][0] != 9 || got.Vectors[2][1] != 3 || got.Tokens.Input != 6 {
		t.Errorf("got %+v", got)
	}
	_, err = ask("status-503", "one")
	if received, _ := client.Received(err); received == nil || received.Code != "k10.unavailable.provider_busy" {
		t.Errorf("a busy provider gives %v", err)
	}
}

func TestScores(t *testing.T) {
	s := start(t, nil)
	var got calls.Scores
	body := map[string]any{
		"target": s.target("some-model"), "query": "two words",
		"documents": []string{"two", "none", "", "words in two"},
	}
	if _, err := s.gateway.Call(s.run(), "rerankAt", client.Input{Body: body}, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Scores, []float64{0.5, 0, 0, 1}) || got.Tokens == nil || got.Tokens.Input != 13 {
		t.Errorf("got %+v, tokens %+v", got.Scores, got.Tokens)
	}
}
