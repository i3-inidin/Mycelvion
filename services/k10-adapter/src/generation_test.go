// Calls for text: what a provider gets and what the gateway gets back.

package main

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-standins/models"
	"github.com/i3-inidin/Mycelvion/libs/go-standins/site"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

func TestAnAnswerComesFromTheProvider(t *testing.T) {
	s := start(t, nil)
	for _, family := range []string{"openai-compatible", "mistral", "anthropic", "bedrock"} {
		t.Run(family, func(t *testing.T) {
			got := s.ask(s.run(), s.over(family, "some-model", "What does the adapter do?"), nil)
			if got.text != "You said: What does the adapter do?" || got.end.FinishReason != calls.Stop {
				t.Errorf("answer %+v", got)
			}
			if tokens := got.end.Tokens; tokens == nil || *tokens != (calls.Tokens{Input: 5, Output: 7}) {
				t.Errorf("tokens %+v", tokens)
			}
		})
	}
	expected := []string{
		"Accept-Encoding", "Anthropic-Version", "Authorization", "Content-Length", "Content-Type", "User-Agent",
		"X-Api-Key",
	}
	for _, question := range s.provider.Questions() {
		for name := range question.Header {
			if !slices.Contains(expected, name) {
				t.Errorf("the provider gets the header %s", name)
			}
		}
	}
	s.Collector.Await(t, "k10-adapter", "mycelvion.k10.providers.duration")
}

func TestAToolCallLeavesAsAWhole(t *testing.T) {
	s := start(t, nil)
	for _, family := range []string{"openai-compatible", "anthropic", "bedrock"} {
		call := s.over(family, models.CallsTool, "Look it up.")
		call["tools"] = []map[string]any{{"name": "lookup", "parameters": map[string]any{
			"type": "object", "required": []string{"word"},
			"properties": map[string]any{"word": map[string]any{"type": "string", "minLength": 6}},
		}}}
		got := s.ask(s.run(), call, nil)
		if len(got.tools) != 1 || got.tools[0].Name != "lookup" ||
			string(got.tools[0].Arguments) != `{"word":"textxx"}` {
			t.Errorf("%s proposes %+v", family, got.tools)
		}
		if got.text != "" || got.end.FinishReason != calls.ToolCalls {
			t.Errorf("%s: answer %+v", family, got)
		}
	}
}

// Whatever a provider does instead of an answer, the gateway learns what it means and nothing else
// (K10 LLD 1.2). The text of the provider repeats the question; it must not get into a log.
func TestWhatComesInsteadOfAnAnswer(t *testing.T) {
	const canary = "Canary-Seven-Nine"
	s := start(t, nil)
	for model, code := range map[string]string{
		"status-400": "k10.invalid.model_input", "status-413": "k10.invalid.model_input",
		"status-401": "k10.unavailable.credential", "status-403": "k10.unavailable.credential",
		"status-402": "k10.unavailable.provider_busy", "status-429": "k10.unavailable.provider_busy",
		"status-529": "k10.unavailable.provider_busy", "status-504": "k10.unavailable.provider_timeout",
		"status-404": "k10.unavailable.provider_failed", "status-500": "k10.unavailable.provider_failed",
		"status-302": "k10.unavailable.provider_failed", models.BreaksOff: "k10.unavailable.provider_failed",
	} {
		t.Run(model, func(t *testing.T) {
			got := s.ask(s.run(), s.question(model, canary), nil)
			if got.code() != code {
				t.Errorf("code %q, expected %q", got.code(), code)
			}
			if model == "status-429" && got.refusal != nil && got.refusal.RetryAfter.Seconds() != 7 {
				t.Errorf("the provider can be asked again after %s", got.refusal.RetryAfter)
			}
		})
	}
	if got := s.ask(s.run(), s.over("bedrock", "status-400", canary), nil); got.code() != "k10.invalid.model_input" {
		t.Errorf("over the interface of Bedrock the code is %q", got.code())
	}
	s.Collector.Await(t, "k10-adapter", "answered with status 400 (refused_for_test, messages[0].content)")
	s.Collector.Await(t, "k10-adapter", "answered with status 400 (RefusedForTest)")
	if strings.Contains(s.Collector.Reported("k10-adapter"), canary) {
		t.Error("the question is in what the unit tells K15")
	}
}

func TestOnlyHostsOfTheOperatorAreCalled(t *testing.T) {
	s := prepare(t)
	s.begin(allowing(t, map[string][]byte{
		"models.example.org": s.site.Anchor, "api.example.org:8443": s.site.Anchor,
	}))
	got := s.ask(s.run(), s.question("some-model", "Hello"), nil)
	if got.code() != "k10.forbidden.provider_host" || got.refusal.Evidence == nil {
		t.Errorf("refused with %+v", got.refusal)
	}
	if len(s.provider.Questions()) != 0 || s.vault.Reads() != 0 {
		t.Error("the provider was called, or the credential was read")
	}
}

// An authority counts only for the host it is named with.
func TestAProviderNeedsATrustedCertificate(t *testing.T) {
	s, other := prepare(t), site.Start(t, models.New(""))
	s.begin(allowing(t, map[string][]byte{s.site.Host: other.Anchor, other.Host: s.site.Anchor}))
	got := s.ask(s.run(), s.question("some-model", "Hello"), nil)
	if got.code() != "k10.unavailable.provider_failed" || len(s.provider.Questions()) != 0 {
		t.Errorf("code %q after %d questions", got.code(), len(s.provider.Questions()))
	}
}

// A model server of the installation stands behind a companion. It needs neither the list of the
// operator nor a credential.
func TestModelServersOfTheInstallation(t *testing.T) {
	s := start(t, allowing(t, nil))
	model := httptest.NewServer(models.New(""))
	defer model.Close()
	target := map[string]any{
		"provider": "local", "family": "openai-compatible", "model": "some-model", "program": "k10-vllm",
		"endpoint": s.Program("k10-vllm", strings.TrimPrefix(model.URL, "http://"), "k10-adapter") + "/v1",
	}
	call := s.question("some-model", "Hello")
	call["target"] = target
	if got := s.ask(s.run(), call, nil); got.text != "You said: Hello" || s.vault.Reads() != 0 {
		t.Errorf("answer %+v, credentials read %d times", got, s.vault.Reads())
	}
	model.Close()
	got := s.ask(s.run(), call, nil)
	if got.code() != "k10.unavailable.provider_failed" || got.refusal.Origin == nil {
		t.Errorf("without the model server: %+v", got.refusal)
	}
	target["program"] = "k10-other"
	if got := s.ask(s.run(), call, nil); got.code() != "k10.unavailable.provider_failed" {
		t.Errorf("a companion with another name answers: %+v", got)
	}
}

func TestAHaltEndsARunningAnswer(t *testing.T) {
	s := start(t, nil)
	got := s.ask(s.run(), s.question(models.Silent, "Hello"), func() {
		s.Halts.Set(halt.Halt{Scope: halt.Installation})
	})
	if got.text != "You " || got.code() != "k10.halted.halt" {
		t.Errorf("answer %+v", got)
	}
	if model := <-s.provider.Left; model != models.Silent {
		t.Errorf("the call to %s has ended", model)
	}
}

// The call to the provider ends when nobody waits for its answer any more, before and after it has
// begun.
func TestACallEndsWithItsCaller(t *testing.T) {
	s := start(t, nil)
	for _, model := range []string{models.Hesitates, models.Silent} {
		ctx, leave := context.WithCancel(s.run())
		if model == models.Hesitates {
			go func() {
				for len(s.provider.Questions()) == 0 {
					time.Sleep(10 * time.Millisecond)
				}
				leave()
			}()
		}
		if got := s.ask(ctx, s.question(model, "Hello"), leave); got.end.FinishReason != "" {
			t.Errorf("answer %+v", got)
		}
		if left := <-s.provider.Left; left != model {
			t.Errorf("the call to %s has ended instead of %s", left, model)
		}
		leave()
	}
	if refused := s.Chain.Entries(""); len(refused) != 0 {
		t.Errorf("the chain has %d entries about callers that left", len(refused))
	}
}
