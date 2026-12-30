// Tests of the calls for text, from the caller to the unit that calls the providers and back.

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
)

// written is a complete answer: the whole of it, or the end of a stream, which has no output.
type written struct {
	Model        string           `json:"model"`
	Provider     string           `json:"provider"`
	Output       []calls.Message  `json:"output"`
	FinishReason string           `json:"finish_reason"`
	Usage        calls.Usage      `json:"usage"`
	Masked       bool             `json:"masked"`
	Fallbacks    int              `json:"fallbacks"`
	Evidence     wire.EvidenceRef `json:"evidence"`
}

// object is a JSON object of a request.
type object = map[string]any

// question asks the model in the installation about data of a class. More adds to it or replaces a part.
func question(class string, more object) object {
	body := object{
		"task": "answer", "data_class": class, "routing": "fixed:home",
		"messages": []object{{"role": "user", "content": "Why?"}},
	}
	maps.Copy(body, more)
	return body
}

// ask lets K05 ask for the employee, and returns the answer or the code of the refusal.
func (s *stage) ask(body object) (*written, string) {
	s.t.Helper()
	var answer written
	if _, code := s.as("k05", employee).call("generate", client.Input{Body: body}, &answer); code != "" {
		return nil, code
	}
	return &answer, ""
}

// told is what comes out of a stream: the parts, and the end or the code of the error.
type told struct {
	parts []string
	end   *written
	code  string
}

// listen asks for a stream and calls heard, which may be nil, after every part.
func (s *stage) listen(ctx context.Context, body object, heard func()) (got told) {
	s.t.Helper()
	body["stream"] = true
	got.code = s.as("k05", employee).watch(ctx, "generate", body, func(name string, data []byte) bool {
		if name == "done" {
			got.end = new(decode[written](s.t, data))
			return false
		}
		got.parts = append(got.parts, name+" "+string(data))
		if heard != nil {
			heard()
		}
		return true
	})
	return got
}

// The parts of the answer that the stand-in gives.
const (
	firstPart = `delta {"text":"You "}`
	lastPart  = `delta {"text":"asked."}`
)

func TestAQuestionGetsAnAnswer(t *testing.T) {
	stage := start(t)
	stage.stock()
	answer, code := stage.ask(question("internal", nil))
	if code != "" {
		t.Fatal(code)
	}
	message := calls.Message{Role: "assistant", Content: "You asked."}
	expected := &written{
		Model: "home", Provider: "house", Output: []calls.Message{message}, FinishReason: "stop",
		Usage: calls.Usage{Input: 1_000, Output: 10, Cents: 0.315}, Evidence: answer.Evidence,
	}
	if !reflect.DeepEqual(answer, expected) || answer.Evidence.Sequence == 0 {
		t.Errorf("answer %+v", answer)
	}
	canonical, err := wire.Canonical(message)
	if err != nil {
		t.Fatal(err)
	}
	if entry := stage.called()[0]; entry.Result != "complete" || entry.Output != wire.SHA256(canonical) ||
		entry.TokensOut != 10 || *entry.Cents != 0.315 {
		t.Errorf("entry %+v", entry)
	}
	booked := stage.purse.only()
	if booked.State != "committed" || booked.Spent != 0.315 || booked.Reserved < booked.Spent {
		t.Errorf("K16 has %+v", booked)
	}
}

// What a caller wants does not reach the model as it is: a passage is marked as data, and a model that
// takes no temperature gets none.
func TestWhatAModelGets(t *testing.T) {
	stage := start(t)
	stage.stock()
	if _, code := stage.ask(question("internal", object{
		"temperature": 0.5, "context": []object{{"text": "A passage.", "passage": wire.NewID()}},
		"messages": []object{
			{"role": "system", "content": "Be short."},
			{"role": "user", "content": []object{{"type": "text", "text": "Why"}, {"type": "text", "text": "not?"}}},
		},
	})); code != "" {
		t.Fatal(code)
	}
	got := stage.outlet.got()[0]
	if len(got.Messages) != 3 || got.Messages[0].Content != "Be short." || got.Messages[2].Content != "Why\nnot?" ||
		!strings.Contains(got.Messages[1].Content, "]\nA passage.\n[end ") {
		t.Errorf("the model gets %+v", got.Messages)
	}
	if got.Temperature != nil || got.Longest != 4_096 || got.person {
		t.Errorf("the adapter got %+v", got)
	}
}

func TestAnAnswerComesAsItIsWritten(t *testing.T) {
	stage := start(t)
	stage.stock()
	got := stage.listen(t.Context(), question("internal", nil), nil)
	if got.code != "" || !slices.Equal(got.parts, []string{firstPart, lastPart}) {
		t.Errorf("the stream has %+v", got)
	}
	expected := written{
		Model: "home", Provider: "house", FinishReason: "stop",
		Usage: calls.Usage{Input: 1_000, Output: 10, Cents: 0.315},
	}
	if got.end == nil {
		t.Fatal("the stream has no end")
	}
	if expected.Evidence = got.end.Evidence; !reflect.DeepEqual(*got.end, expected) || expected.Evidence.Sequence == 0 {
		t.Errorf("the stream ends with %+v", got.end)
	}
}

// What went to the caller cannot be taken back. So the stream says that it is no answer, and nobody
// else writes on. It has cost something all the same.
func TestAStreamThatBreaksOff(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.outlet.breakOff()
	got := stage.listen(t.Context(), question("internal", nil), nil)
	if got.end != nil || got.code != "k10.unavailable.answer_broken" || !slices.Equal(got.parts, []string{firstPart}) {
		t.Errorf("the stream has %+v", got)
	}
	entries := stage.called()
	if len(entries) != 1 || entries[0].Result != "broken" || !entries[0].Estimated ||
		entries[0].Reason != "unavailable.provider_failed" || entries[0].Output == "" {
		t.Errorf("entries %+v", entries)
	}
	if booked := stage.purse.only(); booked.State != "committed" || booked.Spent != *entries[0].Cents {
		t.Errorf("K16 has %+v", booked)
	}
}

// An answer counts only with its proof, and a budget is asked only when the stream has begun.
func TestAStreamCanEndWithAnError(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.Chain.Fail("halted.provider")
	got := stage.listen(t.Context(), question("internal", nil), nil)
	if got.end != nil || got.code != "k10.halted.evidence" || len(got.parts) != 2 {
		t.Errorf("without K13 the stream has %+v", got)
	}
	stage.Chain.Fail("")
	stage.purse.grant(0)
	got = stage.listen(t.Context(), question("internal", nil), nil)
	if got.end != nil || got.code != "k10.forbidden.budget" || len(got.parts) != 0 {
		t.Errorf("without a budget the stream has %+v", got)
	}
}

func TestAHaltEndsAStream(t *testing.T) {
	stage := start(t)
	stage.stock()
	ended := stage.outlet.silence()
	got := stage.listen(t.Context(), question("internal", nil), func() {
		stage.Halts.Set(halt.Halt{Scope: halt.Installation})
	})
	if got.end != nil || got.code != "k10.halted.halt" {
		t.Errorf("the stream has %+v", got)
	}
	stage.stopped(ended, "halted.halt")
}

func TestACallerMayLeave(t *testing.T) {
	stage := start(t)
	stage.stock()
	ended := stage.outlet.silence()
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	if got := stage.listen(ctx, question("internal", nil), leave); got.end != nil {
		t.Errorf("the stream has %+v", got)
	}
	stage.stopped(ended, "cancelled")
}

// stopped checks that a call has ended at the provider too, and is charged and proven for the reason.
func (s *stage) stopped(ended chan error, reason string) {
	s.t.Helper()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			s.t.Errorf("the call to the provider ends with %v", err)
		}
	case <-time.After(patience):
		s.t.Fatal("the provider still works")
	}
	for end := time.Now().Add(patience); len(s.called()) == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	entries := s.called()
	if len(entries) != 1 || entries[0].Result != "stopped" || entries[0].Reason != reason || !entries[0].Estimated {
		s.t.Errorf("entries %+v", entries)
	}
	if booked := s.purse.only(); booked.State != "committed" || booked.Spent == 0 {
		s.t.Errorf("K16 has %+v", booked)
	}
}

// I-19: a text reaches the adapter only for a model that may have data of its class.
func TestATextGoesOnlyWhereItMay(t *testing.T) {
	stage := start(t)
	stage.stock()
	for _, class := range []string{"public", "internal", "confidential", "restricted", "personal-special"} {
		for _, model := range []string{"home", "large", "small", "vectors"} {
			before := len(stage.outlet.got())
			_, code := stage.ask(question(class, object{"routing": "fixed:" + model}))
			allowed := model == "home" && (class == "internal" || class == "restricted")
			if reached := len(stage.outlet.got()) > before; reached != allowed || (code == "") != allowed {
				t.Errorf("%s for %s: reached the adapter %t, %q", class, model, reached, code)
			}
		}
	}
}

func TestWhatK10DoesNotHandOn(t *testing.T) {
	stage := start(t)
	stage.stock()
	system, user := object{"role": "system", "content": "Be short."}, object{"role": "user", "content": "Why?"}
	image := object{"role": "user", "content": []object{{"type": "image", "image_ref": "some/picture"}}}
	for _, test := range []struct {
		name, code string
		more       object
	}{
		{"an image", "k10.unavailable.not_built", object{"messages": []object{image}}},
		{"the task type image", "k10.unavailable.not_built", object{"task": "image"}},
		{"a task type with an operation of its own", "k10.invalid.request", object{"task": "embed"}},
		{"an instruction at the end", "k10.invalid.request", object{"messages": []object{user, system}}},
		{"tools for a model that takes none", "k10.forbidden.no_model",
			object{"tools": []object{{"name": "lookup", "parameters": object{"type": "object"}}}}},
		{"a model that needs masking", "k10.unavailable.masking", object{"routing": "fixed:large"}},
	} {
		if _, code := stage.ask(question("internal", test.more)); code != test.code {
			t.Errorf("%s: %q", test.name, code)
		}
	}
	if got := stage.outlet.got(); len(got) != 0 {
		t.Errorf("the adapter got %+v", got)
	}
}

// I-07: K03 learns what has touched the session of an agent. Only its proxy knows that.
func TestTheMarksOfASessionGoToK03(t *testing.T) {
	stage := start(t)
	stage.stock()
	request := client.Input{
		Body: question("internal", nil), Header: http.Header{decision.SessionHeader: {"ui=1; sd=0; ee=0"}},
	}
	if _, code := stage.as("k06-proxy", employee).call("generate", request, nil); code != "" {
		t.Errorf("from the proxy: %q", code)
	}
	asked := stage.Rules.Asked()
	if marks := asked[len(asked)-1].Session; marks == nil || *marks != (decision.Session{UntrustedInput: true}) {
		t.Errorf("K03 learns %+v", marks)
	}
	if _, code := stage.as("k05", employee).call("generate", request, nil); code != "k10.invalid.request" {
		t.Errorf("from somebody else: %q", code)
	}
}
