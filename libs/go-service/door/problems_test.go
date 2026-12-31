// Tests of what a caller from outside learns about an error.

package door_test

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestNothingAboutTheInsideLeaves(t *testing.T) {
	catalogue := servicetest.Catalogue(t, "k01")
	inner := problem.Shared("k09").New("halted.keys", problem.WithDetail("the store of k09 is closed"))
	failure := catalogue.New("halted.provider", problem.Via("k09", "retrieve", inner), problem.WithDetail("ask k09"),
		problem.WithEvidence(wire.EvidenceRef{Sequence: 7}), problem.WithRetryAfter(1500*time.Millisecond))
	answer := door.Problem(failure)
	text, err := json.Marshal(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	var members map[string]any
	if err := json.Unmarshal(text, &members); err != nil {
		t.Fatal(err)
	}
	expected := []string{"class", "code", "retryable", "status", "title", "type"}
	if named := slices.Sorted(maps.Keys(members)); !slices.Equal(named, expected) {
		t.Errorf("the answer names %q", named)
	}
	if wait := answer.Header.Get("Retry-After"); wait != "2" {
		t.Errorf("the caller waits %q seconds", wait)
	}
}

func TestAWrongRequestCanBeCorrected(t *testing.T) {
	catalogue := servicetest.Catalogue(t, "k01")
	answer := door.Problem(catalogue.New("invalid.request", problem.WithDetail("query: size")))
	if shown, isProblem := answer.Body.(problem.Problem); !isProblem || shown.Detail != "query: size" {
		t.Errorf("the caller learns %+v", answer.Body)
	}
}
