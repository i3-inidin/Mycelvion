// Tests of what is counted about requests that take too long.

package postgres

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

func TestTheRequestThatIsDueFirst(t *testing.T) {
	noon := time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	opened := func(kind requests.Kind, days int) *requests.Request {
		made := requests.Request{Kind: kind}.Open([]requests.Holder{{Component: "k02"}}, noon.AddDate(0, 0, days))
		return &made
	}
	refused := opened(requests.Erasure, 0)
	refused.Refused = true
	found := newLate()
	for _, each := range []*requests.Request{
		opened(requests.Access, 5), opened(requests.Access, 2), opened(requests.Access, 9), refused,
	} {
		found.add(each, noon)
	}
	if first := found.due[requests.Access]; !first.Equal(noon.AddDate(0, 1, 2)) {
		t.Errorf("the first request is due on %s", first)
	}
	if due, known := found.due[requests.Erasure]; known {
		t.Errorf("a refused request is due on %s", due)
	}
}
