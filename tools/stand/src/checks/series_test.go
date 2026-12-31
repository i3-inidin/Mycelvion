// What a series of calls says about an outage.

package checks

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// failed returns the error of K01 for an answer of another component.
func failed(t *testing.T, component, reason string) error {
	t.Helper()
	return problem.Shared("k01").New("unavailable.provider",
		problem.Via(component, "operation", answer(t, component, reason, nil)))
}

// during returns the calls of an outage of ten seconds, one in every second from two seconds before it until
// two after it. Each takes a tenth of a second. Failing says why a call gets nothing that begins then.
func during(failing func(second int) error) (*series, span) {
	start := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	made := &series{}
	for second := -2; second < 12; second++ {
		began := start.Add(time.Duration(second)*time.Second + time.Second/2)
		made.outcomes = append(made.outcomes, outcome{began, began.Add(time.Second / 10), failing(second)})
	}
	return made, span{start, start.Add(10 * time.Second)}
}

func TestWhatAnOutageMayDo(t *testing.T) {
	halt, denial := failed(t, "k10", "halted.evidence"), failed(t, "k10", "forbidden.denied")
	defect, silence := failed(t, "k10", "internal.unexpected"), problem.Shared("k01").New("unavailable.provider")
	between := func(from, until int, err error) func(int) error {
		return func(second int) error {
			if second >= from && second < until {
				return err
			}
			return nil
		}
	}
	never, soon := effect{}, effect{stops: true, within: 3 * time.Second}
	for name, test := range map[string]struct {
		failing func(int) error
		by      effect
		away    bool
		fault   bool
	}{
		"nothing fails and nothing should":     {between(0, 0, nil), never, false, false},
		"a single call fails for no reason":    {between(4, 5, halt), never, false, true},
		"a call fails after the return":        {between(11, 12, halt), never, false, true},
		"it stops at once and comes back":      {between(0, 11, halt), soon, false, false},
		"it stops at the limit":                {between(4, 10, halt), soon, false, false},
		"it stops too late":                    {between(6, 10, halt), soon, false, true},
		"it gets something again in between":   {between(1, 8, halt), soon, false, true},
		"it never stops":                       {between(0, 0, nil), soon, false, true},
		"it is refused, but not with a halt":   {between(1, 10, denial), soon, false, true},
		"it fails with a defect":               {between(1, 10, defect), soon, false, true},
		"there is no answer from what is away": {between(1, 10, silence), soon, true, false},
		"there is no answer from what is not":  {between(1, 10, silence), soon, false, true},
	} {
		made, gone := during(test.failing)
		if found := made.judge(gone, test.by, test.away); (len(found.faults) > 0) != test.fault {
			t.Errorf("%s: %q", name, found.faults)
		}
	}
}

func TestAFindingSaysHowLongAndWhy(t *testing.T) {
	made, gone := during(func(second int) error {
		if second >= 3 && second < 11 {
			return failed(t, "k10", "halted.evidence")
		}
		return nil
	})
	found := made.judge(gone, effect{stops: true, within: 3 * time.Second}, false)
	if found.last != 2500*time.Millisecond || found.back != 600*time.Millisecond || found.failed != 8 {
		t.Errorf("the last call that got something began after %s, the last one failed %s after the return, "+
			"%d failed", found.last, found.back, found.failed)
	}
	if why := found.why(); why != "k10.halted.evidence (8)" {
		t.Errorf("they failed because of %q", why)
	}
	if made.given() != 6 {
		t.Errorf("%d calls got something", made.given())
	}
}

func TestAnOutageIsOverWhenEverythingGoesWellForAWhile(t *testing.T) {
	made, gone := during(func(second int) error {
		if second >= 0 && second < 10 {
			return failed(t, "k10", "halted.evidence")
		}
		return nil
	})
	if last := gone.until.Add(calm - time.Second); made.calmed(last) {
		t.Error("it is over although a call has just failed")
	}
	if made.calmed(gone.until.Add(time.Minute)) {
		t.Error("it is over although nobody has asked for a minute")
	}
	if later := gone.until.Add(calm); !made.calmed(later) {
		t.Error("it is not over although everything goes well")
	}
}

func TestTheReasonNamesWhereAFaultBegan(t *testing.T) {
	origin := problem.Shared("k03").New("halted.provider",
		problem.Via("k13", "append", answer(t, "k13", "halted.keys", nil)))
	k01, body := problem.Shared("k01"), []byte(`{"error":"temporarily_unavailable"}`)
	token := &client.Declared{Status: http.StatusServiceUnavailable, Body: body}
	for _, test := range []struct {
		err      error
		expected string
		proper   bool
	}{
		{
			k01.New("unavailable.provider", problem.Via("k03", "checkAccess", origin)),
			"k03.halted.provider because of k13.halted.keys", true,
		},
		{k01.New("unavailable.provider", problem.WithCause(token)), "temporarily_unavailable", true},
		{
			k01.New("unavailable.provider", problem.WithCause(&client.Declared{
				Status: http.StatusServiceUnavailable, Body: body, Problem: origin,
			})), "k03.halted.provider because of k13.halted.keys", true,
		},
		{fmt.Errorf("the sign-in: %w", uncoded("temporarily_unavailable")), "temporarily_unavailable", true},
		{fmt.Errorf("the sign-in: %w", uncoded("server_error")), "server_error", false},
		{&outside.Fault{Status: http.StatusServiceUnavailable}, "a page with status 503", true},
		{&outside.Fault{Status: http.StatusInternalServerError}, "a page with status 500", false},
		{k01.New("unavailable.provider"), "no answer", false},
		{k01.New("internal.bad_response"), "k01.internal.bad_response", false},
		{&url.Error{Op: "Get", URL: "https://idm.example.org", Err: io.EOF}, "no answer", false},
		{errors.New("there is no login form:\nand here is the page"), "there is no login form:", false},
	} {
		if found := reason(test.err); found != test.expected {
			t.Errorf("%v: %q, expected %q", test.err, found, test.expected)
		}
		if proper(test.err, false) != test.proper {
			t.Errorf("%v: proper is %t", test.err, !test.proper)
		}
	}
}
