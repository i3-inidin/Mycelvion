// Tests of the questions a component can ask, and of the refusal of what is off.

package features

import (
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	codes = "front.contact-verification"
	links = "front.verify-magic-link"

	// offers is an error catalogue with the refusal.
	offers = `{"contract":"k09.errors.v1","errors":[
		{"code":"internal.unexpected","status":500,"title":"Error","reaction":"abort"},
		{"code":"forbidden.feature_off","status":403,"title":"Not offered","reaction":"abort","evidence":true}]}`
)

// newOf returns a follower of a component that nobody runs.
func newOf(t *testing.T, component string, k18 *source, failures *problem.Catalogue) *Follower {
	t.Helper()
	follower, err := newFollower(component, k18.ask, failures, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return follower
}

func TestAQuestionThatNobodyCanAnswerEndsTheStart(t *testing.T) {
	follower := newOf(t, "k06", &source{}, problem.Shared("k06"))
	for name, asked := range map[string][]string{
		"no feature": {}, "a misspelt feature": {"front.agent"},
		"a feature of k01": {agents, voice}, "a hard limit": {"H-01"},
	} {
		if _, err := follower.Switch(asked...); err == nil {
			t.Errorf("a question about %s is possible", name)
		}
		if _, err := follower.Guard(asked...); err == nil {
			t.Errorf("a guard about %s is possible", name)
		}
	}
	if _, err := follower.Guard(agents); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Errorf("a guard without its error: %v", err)
	}
	if _, err := newFollower("k05", nil, problem.Shared("k05"), slog.Default()); err == nil {
		t.Error("a component without features can ask for them")
	}
}

func TestOneOfTheFeaturesIsEnough(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{}
		k18.say(1, place{links, sales})
		follower := newOf(t, "k09", k18, problem.MustLoad("k09", []byte(offers)))
		guard, err := follower.Guard(codes, links)
		if err != nil {
			t.Fatal(err)
		}
		refused(t, guard.Check(sales), "no answer from k18 yet")
		if err := follower.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := guard.Check(sales); err != nil {
			t.Errorf("one feature is on: %v", err)
		}
		refused(t, guard.Check(support), `off in area "support": `+codes+", "+links)
		refused(t, guard.Check(""), "off in area")
	})
}

// refused checks the refusal of a guard and what the log can say about it.
func refused(t *testing.T, err error, cause string) {
	t.Helper()
	found, isProblem := problem.As(err)
	if !isProblem || found.Code != "k09.forbidden.feature_off" || !strings.Contains(err.Error(), cause) {
		t.Errorf("what is off is answered with %v", err)
	}
}
