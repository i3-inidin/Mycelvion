// What somebody gets who asks for the same again and again, and what that says about an outage.

package checks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	// slack is what a call may need from its beginning until the unit looks at a limit of the design.
	slack = time.Second
	// calm is how long everything must go well until an outage counts as over.
	calm = 4 * time.Second
)

// outcome is what came of one call.
type outcome struct {
	began, ended time.Time
	err          error
}

// series has what the calls of a probe got.
type series struct {
	probe
	// run is the one of all calls, by which their entries can be found.
	run wire.ID

	mu       sync.Mutex
	outcomes []outcome
}

// keep calls again and again, all in one run, until the first context ends, and then waits for the last
// answers. Nobody waits for the answer to an earlier call. The calls belong to the second context.
func (s *series) keep(end, calls context.Context) {
	call := callctx.NewCall("operations")
	s.run = call.Run
	calls, done := callctx.With(calls, call)
	defer done()
	var group sync.WaitGroup
	defer group.Wait()
	next := time.NewTicker(s.pause)
	defer next.Stop()
	for {
		group.Go(func() {
			began := time.Now()
			err := s.ask(calls)
			s.mu.Lock()
			defer s.mu.Unlock()
			s.outcomes = append(s.outcomes, outcome{began, time.Now(), err})
		})
		select {
		case <-end.Done():
			return
		case <-next.C:
		}
	}
}

// calmed reports whether everything has gone well for a while.
func (s *series) calmed(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	good := false
	for _, each := range s.outcomes {
		if now.Sub(each.ended) > calm {
			continue
		}
		if each.err != nil {
			return false
		}
		good = true
	}
	return good
}

// given returns how many calls got what they asked for.
func (s *series) given() int {
	count := 0
	for _, each := range s.outcomes {
		if each.err == nil {
			count++
		}
	}
	return count
}

// span is the time without a part of the platform: from the moment at which it was gone for sure until the
// one at which it began to come back.
type span struct{ from, until time.Time }

// finding is what a series says about an outage.
type finding struct {
	// last is when the last call began that got something without the part, counted from its loss. Back is
	// when the last call failed, counted from its return.
	last, back time.Duration
	longest    time.Duration
	failed     int
	reasons    map[string]int
	faults     []string
}

// effect is what an outage does to a probe: nothing, or it gets nothing any more after a time at the latest.
type effect struct {
	stops  bool
	within time.Duration
}

// judge looks at a series. If the outage does nothing to it, no call may fail. Otherwise a call that begins
// after the limit may get nothing until the part comes back. Away says that the part is what the probe itself
// asks.
func (s *series) judge(gone span, by effect, away bool) finding {
	found := finding{reasons: map[string]int{}}
	refused := false
	for _, each := range s.outcomes {
		found.longest = max(found.longest, each.ended.Sub(each.began))
		since := each.began.Sub(gone.from)
		during := since > 0 && each.ended.Before(gone.until)
		switch {
		case each.err != nil:
			found.miss(each, gone, away)
			refused = refused || during && since > by.within
		case during:
			found.last = max(found.last, since)
		}
	}
	switch {
	case !by.stops:
		if found.failed > 0 {
			found.fault("calls fail that need nothing from what is away")
		}
	case found.last > by.within+slack:
		found.fault("a call still gets something after " + rounded(found.last))
	case !refused:
		found.fault("no call shows that there is nothing to get any more")
	}
	return found
}

// miss counts a call that got nothing.
func (f *finding) miss(one outcome, gone span, away bool) {
	f.failed++
	f.reasons[reason(one.err)]++
	f.back = max(f.back, one.ended.Sub(gone.until))
	if !proper(one.err, away) {
		f.fault("a call does not end with a halt, but so: " + reason(one.err))
	}
}

// fault adds something that is wrong, once.
func (f *finding) fault(what string) {
	if !slices.Contains(f.faults, what) {
		f.faults = append(f.faults, what)
	}
}

// why returns the reasons of the failed calls, each with its number.
func (f *finding) why() string {
	var parts []string
	for _, each := range slices.Sorted(maps.Keys(f.reasons)) {
		parts = append(parts, fmt.Sprintf("%s (%d)", each, f.reasons[each]))
	}
	return strings.Join(parts, ", ")
}

// proper reports whether a call failed as the design wants it: a unit says that it halts, or that something
// it needs is missing (ADR-0042). Only who asks a part that is away gets no answer at all.
func proper(err error, away bool) bool {
	var (
		received, answered = client.Received(err)
		own, isOwn         = problem.As(err)
		declared           *client.Declared
		page               *outside.Fault
		back               uncoded
	)
	switch {
	case answered:
		return received.Class == problem.Halted || received.Class == problem.Unavailable
	case errors.As(err, &declared):
		return declared.Status == http.StatusServiceUnavailable
	case errors.As(err, &page):
		return page.Status == http.StatusServiceUnavailable
	case errors.As(err, &back):
		return back == "temporarily_unavailable"
	case isOwn && own.Class != problem.Unavailable:
		return false
	}
	return away
}

// reason says in short why a call failed: with the code of the unit that was asked, and with the first one
// if the fault was somewhere else.
func reason(err error) string {
	var (
		received, answered = client.Received(err)
		own, isOwn         = problem.As(err)
		declared           *client.Declared
		page               *outside.Fault
		back               uncoded
		way                *url.Error
	)
	switch {
	case answered:
		return known(received)
	case errors.As(err, &declared):
		return said(declared)
	case errors.As(err, &page):
		return fmt.Sprintf("a page with status %d", page.Status)
	case errors.As(err, &back):
		return string(back)
	case isOwn && own.Class != problem.Unavailable:
		return own.Code
	case isOwn || errors.As(err, &way):
		return "no answer"
	}
	text, _, _ := strings.Cut(err.Error(), "\n")
	return text
}

// known returns the code of a problem, and that of its origin if it began elsewhere.
func known(received *problem.Problem) string {
	if first := received.First().Code; first != received.Code {
		return received.Code + " because of " + first
	}
	return received.Code
}

// said returns the code in an answer of the token endpoint (RFC 6749, 5.2), and where it began if K02 says so.
func said(declared *client.Declared) string {
	if declared.Problem != nil {
		return known(declared.Problem)
	}
	var answer struct {
		Code string `json:"error"`
	}
	if json.Unmarshal(declared.Body, &answer) != nil || answer.Code == "" {
		return fmt.Sprintf("status %d", declared.Status)
	}
	return answer.Code
}

// rounded returns a time as people read it.
func rounded(duration time.Duration) string {
	return duration.Round(100 * time.Millisecond).String()
}
