package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/adapters/gateway"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/domain/measuring"
)

// The models of the stand-in: one that nobody admitted, one that knows all answers, one that knows none.
const (
	refused = "example/refused"
	wise    = "example/wise"
	silent  = "example/silent"
)

// object is a JSON object.
type object map[string]any

// k10 is a stand-in for the gateway.
type k10 struct {
	sets []measuring.Set

	mu      sync.Mutex
	results map[string][]measuring.Result
	// runs has the run of the last question for each model and task type.
	runs map[string]wire.ID
	// oddities is what a real gateway would not have taken.
	oddities []string
}

// startK10 starts the stand-in and returns it with its address.
func startK10(t *testing.T, kernel *trusttest.Kernel) (*k10, string) {
	t.Helper()
	sets, err := measuring.Sets()
	if err != nil {
		t.Fatal(err)
	}
	played := &k10{sets: sets, results: map[string][]measuring.Result{}, runs: map[string]wire.ID{}}
	return played, kernel.Serve("k10", server.Settings{
		Catalogue: api.Catalogue, Verifier: kernel.Issuer.Verifier("k10"),
		Provided: []server.Provided{{Contract: gateway.Contract, Handlers: server.Handlers{
			"listModels": played.listModels, "generate": played.generate, "recordQuality": played.recordQuality,
		}}},
	})
}

// entry returns a model as the catalogue shows it. The caller holds the lock.
func (k *k10) entry(id string) object {
	return object{
		"id": id, "provider": "example", "version": "7", "state": "measuring", "capabilities": []string{"text"},
		"context_window": 100_000, "prices": object{"input_per_mtok_cents": 1, "output_per_mtok_cents": 1},
		"data_classes_proposed": []string{"public"}, "results": k.results[id],
	}
}

// listModels answers the operation of the same name.
func (k *k10) listModels(context.Context, *server.Request) (*server.Answer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return server.JSON(http.StatusOK, []object{k.entry(refused), k.entry(wise), k.entry(silent)}), nil
}

// generate answers the operation of the same name for the model that the call names.
func (k *k10) generate(_ context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		Task      string `json:"task"`
		DataClass string `json:"data_class"`
		Routing   string `json:"routing"`
		Messages  []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	model, answer := strings.TrimPrefix(asked.Routing, "fixed:"), "That is hard to say."
	k.mu.Lock()
	defer k.mu.Unlock()
	if request.Call.Purpose != "operations" || request.Call.Token.Subject != "s-k10" || asked.DataClass != "public" {
		k.oddities = append(k.oddities, "a question with other rights")
	}
	k.runs[model+asked.Task] = request.Call.Run
	switch model {
	case refused:
		return nil, api.Catalogue.New("forbidden.no_model")
	case wise:
		answer = k.right(asked.Task, asked.Messages[1].Content)
	}
	return server.JSON(http.StatusOK, object{
		"model": model, "provider": "example", "finish_reason": "stop", "masked": false, "fallbacks": 0,
		"output":   []object{{"role": "assistant", "content": answer}},
		"usage":    object{"input_tokens": 10, "output_tokens": 5, "cost_cents": 0.1},
		"evidence": object{"sequence": 1, "hash": "sha256:" + strings.Repeat("0", 64)},
	}), nil
}

// right returns an answer that says all a question asks for.
func (k *k10) right(task, question string) string {
	var said []string
	for _, set := range k.sets {
		for _, each := range set.Cases {
			if set.Task == task && each.Question == question {
				for _, forms := range each.Says {
					said = append(said, forms[0])
				}
			}
		}
	}
	return strings.Join(said, " ")
}

// recordQuality answers the operation of the same name.
func (k *k10) recordQuality(_ context.Context, request *server.Request) (*server.Answer, error) {
	var result measuring.Result
	if err := request.Decode(&result); err != nil {
		return nil, err
	}
	model := request.Path["model"]
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.runs[model+result.Task] != request.Call.Run {
		k.oddities = append(k.oddities, "a result in another run than its questions")
	}
	k.results[model] = append(k.results[model], result)
	return server.JSON(http.StatusCreated, k.entry(model)), nil
}

// await waits until something is the case.
func await(t *testing.T, what string, isSo func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !isSo(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("after a minute still not: %s", what)
		}
	}
}

// Every model gets a score for each task type by its own answers. One that K10 refuses gets none, and
// the unit says why.
func TestModelsAreMeasured(t *testing.T) {
	kernel := trusttest.New(t)
	played, address := startK10(t, kernel)
	unit := kernel.Start(component(), map[string]string{"K10_ADDRESS": address, "QUALITY_PAUSE": "1s"})
	unit.Address()
	await(t, "all results", func() bool {
		played.mu.Lock()
		defer played.mu.Unlock()
		return len(played.results[silent]) == len(played.sets)
	})
	report := unit.Report()
	if !report.Ready || len(report.Notices) != 1 ||
		!strings.Contains(report.Notices[0], refused+": answer@1: k10.forbidden.denied: k10.forbidden.no_model") {
		t.Errorf("the unit says %+v", report)
	}
	played.mu.Lock()
	defer played.mu.Unlock()
	if len(played.oddities) != 0 || len(played.results[refused]) != 0 {
		t.Errorf("the gateway got %v and %d results of a model that it refuses",
			played.oddities, len(played.results[refused]))
	}
	for index, set := range played.sets {
		for model, score := range map[string]float64{wise: 1, silent: 0} {
			result := played.results[model][index]
			if result.TestSet != set.Name() || result.Version != "7" || result.Score != score ||
				result.Cases != len(set.Cases) {
				t.Errorf("%s has the result %+v in %s", model, result, set.Name())
			}
		}
	}
}

// Without the gateway the unit works on, and says that there is nothing to measure by.
func TestWithoutTheGateway(t *testing.T) {
	kernel := trusttest.New(t)
	unit := kernel.Start(component(), map[string]string{"K10_ADDRESS": "https://127.0.0.1:1"})
	unit.Address()
	await(t, "the notice", func() bool {
		return slices.ContainsFunc(unit.Report().Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "measurements: catalogue: k10.unavailable.provider")
		})
	})
}
