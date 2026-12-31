// Tests of what a unit knows about its health: since when it is ready or not, and because of whom.

package unit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

func TestHealthKnowsSinceWhen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		health := newHealth(Component{Workload: "k09"})
		var gone atomic.Bool
		health.Add("database", func() error {
			if gone.Load() {
				return errors.New("does not answer")
			}
			return nil
		})
		ctx, end := context.WithCancel(t.Context())
		defer end()
		go func() { _ = health.watch(ctx) }()
		expect := func(ready bool, change time.Time) {
			t.Helper()
			time.Sleep(time.Minute)
			report := health.Report()
			if late := report.Since.Sub(change); report.Ready != ready || late < 0 || late > healthPause {
				t.Errorf("ready is %t, noticed %s after the change", report.Ready, late)
			}
		}
		began := time.Now()
		expect(false, began)
		health.started(nil)
		working := time.Now()
		expect(true, working)
		expect(true, working)
		gone.Store(true)
		expect(false, time.Now())
	})
}

func TestHealthNamesEachMissingComponentOnce(t *testing.T) {
	health, catalogue := newHealth(Component{Workload: "k09"}), problem.Shared("k09")
	health.started(nil)
	halt := catalogue.New("halted.halt_state", problem.WithProvider("k14"))
	for name, reason := range map[string]error{
		"halt state": halt, "work": fmt.Errorf("does not go on: %w", halt), "program": errors.New("does not answer"),
	} {
		health.Add(name, func() error { return reason })
	}
	report, want := health.Report(), []Missing{{Component: "k14", Code: "k09.halted.halt_state"}}
	if len(report.Reasons) != 3 || !slices.Equal(report.WaitsFor, want) {
		t.Errorf("the unit says %+v", report)
	}
}

func TestAnAnswerIsNotOlderThanItsQuestion(t *testing.T) {
	health, looks, answers := newHealth(Component{Workload: "k09"}), make(chan struct{}), make(chan error)
	health.started(nil)
	health.Add("database", func() error {
		looks <- struct{}{}
		return <-answers
	})
	ask := func() <-chan Report {
		answer := make(chan Report, 1)
		go func() { answer <- health.Report() }()
		return answer
	}
	first := ask()
	<-looks
	second := ask()
	answers <- nil
	<-looks
	answers <- errors.New("does not answer")
	if report := <-first; !report.Ready {
		t.Errorf("the first answer is %+v", report)
	}
	if report := <-second; report.Ready {
		t.Error("the second answer is from before its question")
	}
}
