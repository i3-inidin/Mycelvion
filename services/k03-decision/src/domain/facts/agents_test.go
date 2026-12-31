// Tests of what K03 remembers about agents, in simulated time.

package facts

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// office is a stand-in for K02 that takes a second to answer about an agent, and two about its claims.
type office struct {
	mu                sync.Mutex
	agents, claims    int
	noAgent, noClaims error
}

func (o *office) Agent(_ context.Context, named Instance) (*Agent, error) {
	o.mu.Lock()
	o.agents++
	o.mu.Unlock()
	time.Sleep(time.Second)
	return &Agent{ID: named.Agent, State: "active"}, o.noAgent
}

func (o *office) Delegated(_ context.Context, claims Claims) (Delegated, error) {
	o.mu.Lock()
	o.claims++
	o.mu.Unlock()
	time.Sleep(2 * time.Second)
	return Delegated{Delegation: &Delegation{ID: claims.Delegation}}, o.noClaims
}

// An agent that acts for anna.
var (
	runs  = Instance{Agent: "a-01h2xcejqtf2nbrexx3vqjhp44", Runtime: wire.NewID()}
	hired = Claims{Principal: anna, Delegation: wire.NewID(), Step: string(wire.NewID()) + "/1"}
)

// acting asks who acts for anna.
func acting(t *testing.T, known *Agents) Acting {
	t.Helper()
	found, err := known.Acting(t.Context(), runs, hired)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAgentAndClaimsAreAskedForAtTheSameTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &office{}
		known := NewAgents(k02)
		started := time.Now()
		found := acting(t, known)
		if took := time.Since(started); took != 2*time.Second || !found.Asked.Equal(started) {
			t.Errorf("answer after %s, asked at %s", took, found.Asked)
		}
		if found.Agent.ID != runs.Agent || found.Delegation.ID != hired.Delegation {
			t.Errorf("answer %+v", found)
		}
		time.Sleep(MaxAge - 3*time.Second)
		if acting(t, known); k02.agents != 1 || k02.claims != 1 || known.Age() != MaxAge-time.Second {
			t.Errorf("K02 was asked %d and %d times; the oldest answer is %s old", k02.agents, k02.claims, known.Age())
		}
		time.Sleep(time.Second)
		if acting(t, known); k02.agents != 2 || k02.claims != 2 {
			t.Errorf("after ten seconds K02 was asked %d and %d times", k02.agents, k02.claims)
		}
	})
}

func TestCutOffDropsWhatItIsAbout(t *testing.T) {
	for _, test := range []struct {
		kind, id       string
		agents, claims int
	}{
		{"agent", string(runs.Agent), 2, 1},
		{"runtime", string(runs.Runtime), 2, 1},
		{"principal", string(anna), 1, 2},
		{"delegation", string(hired.Delegation), 1, 2},
		{"delegation", string(wire.NewID()), 1, 1},
		{"principal", string(bob), 1, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			k02 := &office{}
			known := NewAgents(k02)
			acting(t, known)
			known.Forget(test.kind, test.id)
			if acting(t, known); k02.agents != test.agents || k02.claims != test.claims {
				t.Errorf("%s: K02 was asked %d and %d times", test.kind, k02.agents, k02.claims)
			}
			known.ForgetAll()
			if acting(t, known); k02.agents != test.agents+1 || k02.claims != test.claims+1 {
				t.Errorf("K02 was asked %d and %d times after everything was dropped", k02.agents, k02.claims)
			}
		})
	}
}

func TestHalfAnAnswerAboutAnAgentIsNone(t *testing.T) {
	broken := errors.New("not reachable")
	for _, k02 := range []*office{{noAgent: broken}, {noClaims: broken}} {
		synctest.Test(t, func(t *testing.T) {
			found, err := NewAgents(k02).Acting(t.Context(), runs, hired)
			if !errors.Is(err, broken) || found.Agent != nil {
				t.Errorf("answer %+v, %v", found, err)
			}
		})
	}
}
