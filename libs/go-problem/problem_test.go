// Tests of problems, the error chain and the catalogue (ADR-0042).

package problem

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const testHash = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// catalogueFor makes a component's catalogue out of the shared reasons.
func catalogueFor(t *testing.T, component string) *Catalogue {
	t.Helper()
	return Shared(component)
}

func TestNewTakesStatusTitleAndRetryFromTheCatalogue(t *testing.T) {
	created := catalogueFor(t, "k13").New("halted.keys", WithCause(errors.New("dial tcp: refused")))
	if created.Code != "k13.halted.keys" || created.Status != 503 || !created.Retryable {
		t.Errorf("unexpected problem: %+v", created)
	}
	if created.Class != Halted || created.Title != "Halted" {
		t.Errorf("class %q, title %q", created.Class, created.Title)
	}
	if !strings.Contains(created.Error(), "refused") {
		t.Errorf("the log text %q lacks the cause", created.Error())
	}
}

func TestUnknownCodeNeverLeavesTheComponent(t *testing.T) {
	created := catalogueFor(t, "k13").New("halted.made_up")
	if created.Code != "k13.internal.unexpected" {
		t.Errorf("code %q left the component", created.Code)
	}
	if !strings.Contains(created.Error(), "halted.made_up") {
		t.Errorf("the log text %q does not name the unknown code", created.Error())
	}
}

func TestChainKeepsTheOriginOverSeveralHops(t *testing.T) {
	evidence := wire.EvidenceRef{Sequence: 7, Hash: testHash}
	first := catalogueFor(t, "k18").New("halted.keys", WithEvidence(evidence))
	second := catalogueFor(t, "k13").New("halted.keys", Via("k18", "wrapKey", first))
	third := catalogueFor(t, "k05").New("unavailable.provider", Via("k13", "writeEntry", second))

	if third.Origin == nil || third.Origin.Code != "k18.halted.keys" {
		t.Fatalf("origin is %+v", third.Origin)
	}
	if third.Origin.Evidence == nil || *third.Origin.Evidence != evidence {
		t.Errorf("evidence of the origin is %+v", third.Origin.Evidence)
	}
	want := []Hop{
		{Component: "k18", Operation: "wrapKey", Code: "k18.halted.keys"},
		{Component: "k13", Operation: "writeEntry", Code: "k13.halted.keys"},
	}
	if len(third.Hops) != len(want) || third.Hops[0] != want[0] || third.Hops[1] != want[1] {
		t.Errorf("hops are %+v, want %+v", third.Hops, want)
	}
}

func TestChainIsBounded(t *testing.T) {
	catalogue := catalogueFor(t, "k05")
	current := catalogue.New("unavailable.provider")
	for range 40 {
		current = catalogue.New("unavailable.provider", Via("k05", "loop", current))
	}
	if len(current.Hops) != maxHops {
		t.Errorf("chain has %d hops, want %d", len(current.Hops), maxHops)
	}
}

func TestAnswerRoundTrip(t *testing.T) {
	catalogue := catalogueFor(t, "k16")
	sent := catalogue.New("unavailable.overloaded",
		WithRetryAfter(1500*time.Millisecond), WithCause(errors.New("queue length 1000")))
	recorder := httptest.NewRecorder()
	if err := Write(recorder, sent); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(recorder.Body.String(), "queue length") {
		t.Error("the exact cause left the component")
	}
	response := recorder.Result()
	defer func() { _ = response.Body.Close() }()
	received, err := Read(response)
	if err != nil {
		t.Fatal(err)
	}
	if received.Code != sent.Code || received.RetryAfter != 2*time.Second || !received.Retryable {
		t.Errorf("received %+v", received)
	}
}

func TestOnlyTheComponentKnowsWhomItLacks(t *testing.T) {
	catalogue := catalogueFor(t, "k05")
	refused := catalogue.New("halted.evidence", Via("k13", "writeEntry", catalogueFor(t, "k13").New("halted.keys")))
	silent := catalogue.New("halted.halt_state", WithProvider("k14"), WithCause(errors.New("no answer")))
	own := errors.New("disk full")
	for _, each := range []struct {
		err  error
		want []string
	}{
		{nil, nil}, {own, nil}, {catalogue.New("internal.unexpected", WithCause(own)), nil},
		{refused, []string{"k13"}},
		{catalogue.New("internal.unexpected", WithCause(fmt.Errorf("later: %w", silent))), []string{"k14"}},
		{errors.Join(own, refused, silent), []string{"k13", "k14"}},
	} {
		var found []string
		for _, lacking := range Lacking(each.err) {
			found = append(found, lacking.Provider)
		}
		if !slices.Equal(found, each.want) {
			t.Errorf("%v lacks %v, expected %v", each.err, found, each.want)
		}
	}
	recorder := httptest.NewRecorder()
	if err := Write(recorder, silent); err != nil || strings.Contains(recorder.Body.String(), "k14") {
		t.Errorf("the caller gets %s, %v", recorder.Body.String(), err)
	}
}

func TestReadRefusesAnswersThatAreNoProblem(t *testing.T) {
	for name, answer := range map[string]struct{ contentType, body string }{
		"wrong media type": {"application/json", `{"code":"k13.halted.log","status":503}`},
		"not JSON":         {ContentType, `oops`},
		"unknown code":     {ContentType, `{"code":"panic","status":503}`},
		"other status":     {ContentType, `{"code":"k13.halted.log","status":200}`},
	} {
		recorder := httptest.NewRecorder()
		recorder.Header().Set("Content-Type", answer.contentType)
		recorder.WriteHeader(503)
		_, _ = recorder.WriteString(answer.body)
		response := recorder.Result()
		if got, err := Read(response); !errors.Is(err, ErrNotAProblem) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
		_ = response.Body.Close()
	}
}

func TestDecodeReadsTheMessageOfAnEvent(t *testing.T) {
	received, err := Decode([]byte(`{"code":"k13.halted.log","evidence":{"sequence":7,"hash":"` + testHash + `"}}`))
	if err != nil || received.Code != "k13.halted.log" || received.Evidence == nil || received.Evidence.Sequence != 7 {
		t.Errorf("got %+v, %v", received, err)
	}
	for _, message := range []string{"oops", `{"code":"panic"}`, `{}`} {
		if got, err := Decode([]byte(message)); !errors.Is(err, ErrNotAProblem) {
			t.Errorf("%s: got %+v, %v", message, got, err)
		}
	}
}

func TestFromKeepsOwnProblemsAndHidesOthers(t *testing.T) {
	catalogue := catalogueFor(t, "k13")
	own := catalogue.New("invalid.context")
	if got := catalogue.From(own); got != own {
		t.Errorf("own problem became %+v", got)
	}
	foreign := catalogueFor(t, "k18").New("halted.keys")
	if got := catalogue.From(foreign); got.Code != "k13.internal.unexpected" {
		t.Errorf("a foreign problem leaves as %q", got.Code)
	}
}

func TestLoadRefusesAForeignCatalogue(t *testing.T) {
	if _, err := Load("k13", []byte(`{"contract":"k14.errors.v1","errors":[]}`)); err == nil {
		t.Error("the catalogue of another component is accepted")
	}
}

func TestEveryReasonHasTextsAndAReaction(t *testing.T) {
	for _, entry := range catalogueFor(t, "k01").Entries() {
		if entry.AdminMessage == "" || entry.PersonMessage == "" || entry.Reaction == "" {
			t.Errorf("%s is incomplete: %+v", entry.Code, entry)
		}
		if entry.Reaction == WaitOnce && entry.Wait() <= 0 {
			t.Errorf("%s repeats without a wait", entry.Code)
		}
	}
}
