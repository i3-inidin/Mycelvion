// Credentials: read once, given up when K18 says so, and never replaced by anything else.

package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/secrets"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

func TestWithoutACredentialNobodyIsCalled(t *testing.T) {
	s := start(t, nil)
	for _, each := range []struct{ name, value, failure, code string }{
		{"unknown", "", "", "k10.unavailable.credential"},
		{"broken", "two\nlines", "", "k10.unavailable.credential"},
		{"unreachable", "first", "halted.evidence", "k10.halted.keys"},
	} {
		if each.name != "unknown" {
			s.vault.set(each.name, each.value, each.failure)
		}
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

// The provider has a new credential. Until K18 has it too, every call is refused, and K18 is not asked
// again with each of them.
func TestARotatedCredential(t *testing.T) {
	s := prepare(t)
	carrier := eventstest.Start(t, s.Installation,
		transport.Unit{Workload: "k18-secrets", Publishes: secrets.Events},
		transport.Unit{Workload: "k10-adapter", Watches: []transport.Follow{
			{Provider: secrets.Events, Subject: "mycelvion.k18.secrets"},
		}})
	s.begin(carrier.Settings())
	s.unit.Log.Attribute(t, "event transport connected", "")
	ask := func() string { return s.ask(s.run(), s.question("some-model", "Hello"), nil).code() }
	if first, second := ask(), ask(); first+second != "" || s.vault.asked() != 1 {
		t.Fatalf("%q and %q after %d questions to K18", first, second, s.vault.asked())
	}
	s.provider.Accept("second")
	for range 3 {
		if code := ask(); code != "k10.unavailable.credential" {
			t.Errorf("a credential that is not valid any more gives %q", code)
		}
	}
	if s.vault.asked() != 1 {
		t.Errorf("K18 was asked %d times", s.vault.asked())
	}
	s.vault.set("main", "second", "")
	s.rotate(carrier)
	for end := time.Now().Add(patience); ask() != ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the new value is not used")
		}
	}
	if s.vault.asked() != 2 {
		t.Errorf("K18 was asked %d times", s.vault.asked())
	}
}

// rotate lets K18 say that it has a new value.
func (s *stage) rotate(carrier *eventstest.Transport) {
	s.t.Helper()
	announce := func(ctx context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, secrets.Events)
		if err != nil {
			return err
		}
		event, err := bus.New(wire.NewID(), "k18.secret.changed", map[string]any{
			"owner": "k10-adapter", "name": "main", "version": 2, "change": "rotated",
		})
		if err != nil {
			return err
		}
		return base.Await(ctx, "k18-nats", func(ctx context.Context) error { return bus.Publish(ctx, event) })
	}
	if _, err := unittest.Run(s.t, s.Installation, "k18-secrets", carrier.Settings(), announce); err != nil {
		s.t.Fatal(err)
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
