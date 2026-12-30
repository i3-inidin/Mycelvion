// Tests of the comparison with a history in memory.

package deviations_test

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

const (
	agent  = "a-01hv5w7q3k8y2m4n6r9t0b1c2d"
	denied = "k11.forbidden.denied"
	broken = "k11.internal.unexpected"
)

// now is the moment of the comparisons in these tests.
var now = time.Date(2026, 12, 30, 14, 20, 0, 0, time.UTC)

// something has happened at a time.
type something struct {
	at time.Time
	deviations.Tally
}

// stage has a history, and it keeps what the detector finds in it.
type stage struct {
	t        *testing.T
	detector *deviations.Detector
	happened []something
	// days is on how many days before now units have reported.
	days  int
	away  error
	deaf  error
	heard []deviations.Finding
}

func newStage(t *testing.T) *stage {
	made := &stage{t: t, days: 7}
	made.detector = deviations.New(made, made, deviations.Limits{Events: 20, Deviation: 4},
		slog.New(slog.DiscardHandler))
	return made
}

// Errors implements deviations.Source.
func (s *stage) Errors(_ context.Context, until time.Time, length time.Duration) ([]deviations.Tally, error) {
	var found []deviations.Tally
	for _, each := range s.happened {
		if !each.at.After(until) && each.at.After(until.Add(-length)) {
			found = append(found, each.Tally)
		}
	}
	return found, s.away
}

// Heard implements deviations.Source.
func (s *stage) Heard(_ context.Context, until time.Time, _ time.Duration) (bool, error) {
	return !until.Before(now.AddDate(0, 0, -s.days)), s.away
}

// Tell implements deviations.Teller.
func (s *stage) Tell(_ context.Context, finding deviations.Finding) error {
	if s.deaf == nil {
		s.heard = append(s.heard, finding)
	}
	return s.deaf
}

// refused lets an agent be refused so many times, some minutes before now.
func (s *stage) refused(minutes, times int) {
	s.happen(minutes, deviations.Tally{Dimension: deviations.Agent, Name: agent, Code: denied, Events: float64(times)})
}

// happen lets something happen some minutes before now.
func (s *stage) happen(minutes int, tally deviations.Tally) {
	s.happened = append(s.happened, something{now.Add(-time.Duration(minutes) * time.Minute), tally})
}

// usually lets an agent be refused so many times in the same hour of the days before.
func (s *stage) usually(times ...int) {
	for day, each := range times {
		s.refused((day+1)*24*60+30, each)
	}
}

// look compares some minutes after now and returns what was found.
func (s *stage) look(minutes int) []deviations.Finding {
	s.t.Helper()
	s.heard = nil
	if err := s.detector.Look(s.t.Context(), now.Add(time.Duration(minutes)*time.Minute)); err != nil {
		s.t.Fatal(err)
	}
	return s.heard
}

func TestWhatIsFarMoreThanUsualIsFound(t *testing.T) {
	for name, one := range map[string]struct {
		today  int
		before []int
		found  bool
	}{
		"never before":                 {20, nil, true},
		"never before, but too few":    {19, nil, false},
		"as always":                    {30, []int{31, 28, 30, 33, 29, 30, 32}, false},
		"far more than always":         {60, []int{31, 28, 30, 33, 29, 30, 32}, true},
		"a little more than exactly":   {115, []int{100, 100, 100, 100, 100, 100, 100}, false},
		"far more than exactly":        {141, []int{100, 100, 100, 100, 100, 100, 100}, true},
		"much, but it changes greatly": {200, []int{10, 150, 40, 90, 5, 170, 20}, false},
		"less than always":             {20, []int{100, 100, 100, 100, 100, 100, 100}, false},
	} {
		s := newStage(t)
		s.usually(one.before...)
		s.refused(10, one.today)
		if found := s.look(0); (len(found) == 1) != one.found {
			t.Errorf("%s: found %+v", name, found)
		}
	}
}

func TestAFindingSaysWhatWasCompared(t *testing.T) {
	s := newStage(t)
	s.usually(2, 2, 2, 2, 2, 2, 2)
	s.refused(10, 20)
	s.happen(10, deviations.Tally{
		Dimension: deviations.Agent, Name: agent, Code: "k11.forbidden.purpose", Events: 5,
	})
	found := s.look(0)
	if len(found) != 1 {
		t.Fatalf("found %+v", found)
	}
	one := found[0]
	one.Deviation = math.Round(one.Deviation*10) / 10
	want := deviations.Finding{
		Subject: deviations.Subject{Dimension: deviations.Agent, Name: agent, Metric: deviations.Refused},
		Code:    denied, Events: 25, Usual: 2, Deviation: 16.3, Window: time.Hour,
	}
	if one != want {
		t.Errorf("found %+v, not %+v", one, want)
	}
}

func TestEveryDimensionAndMetricIsComparedAlone(t *testing.T) {
	s := newStage(t)
	var want []deviations.Subject
	for _, dimension := range []deviations.Dimension{
		deviations.ActionType, deviations.Agent, deviations.Component, deviations.Tool,
	} {
		s.happen(5, deviations.Tally{Dimension: dimension, Name: "same", Code: broken, Events: 21})
		s.happen(5, deviations.Tally{Dimension: dimension, Name: "same", Code: denied, Events: 22})
		want = append(want, deviations.Subject{Dimension: dimension, Name: "same", Metric: deviations.Failed},
			deviations.Subject{Dimension: dimension, Name: "same", Metric: deviations.Refused})
	}
	var found []deviations.Subject
	for _, each := range s.look(0) {
		found = append(found, each.Subject)
	}
	if !slices.Equal(found, want) {
		t.Errorf("found %+v, not %+v", found, want)
	}
}

func TestHaltsAndMistakesDoNotCount(t *testing.T) {
	for code, counts := range map[string]bool{
		"k09.forbidden.edge": true, "k09.unavailable.provider": true, "k09.internal.bad_response": true,
		"k09.halted.halt": false, "k09.halted.evidence": false, "k09.halted.halt_state": false,
		"k09.invalid.request": false, "k09.conflict.idempotency": false,
		"k09.unavailable.not_built": false, "k09.unavailable.overloaded": false, "ok": false,
	} {
		s := newStage(t)
		s.happen(5, deviations.Tally{Dimension: deviations.Component, Name: "k09", Code: code, Events: 500})
		if found := s.look(0); (len(found) == 1) != counts {
			t.Errorf("%s: found %+v", code, found)
		}
	}
}

func TestTooFewDaysFindNothing(t *testing.T) {
	for days, finds := range map[int]bool{0: false, 2: false, 3: true, 7: true} {
		s := newStage(t)
		s.days = days
		s.refused(5, 500)
		found := s.look(0)
		if (len(found) == 1) != finds || s.detector.Days() != days {
			t.Errorf("%d days: found %+v, compared with %d", days, found, s.detector.Days())
		}
	}
}

func TestAfterAFindingTheCountBeginsAnew(t *testing.T) {
	s := newStage(t)
	s.refused(5, 25)
	s.refused(-1, 19)
	s.refused(-7, 30)
	s.refused(-20, 21)
	s.refused(-75, 3)
	for _, one := range []struct {
		minutes int
		window  time.Duration
		events  float64
	}{
		{0, time.Hour, 25},
		{1, 0, 0}, {4, 0, 0}, {5, 0, 0}, {6, 0, 0}, // 19 are too few
		{10, 10 * time.Minute, 49}, // all since the finding
		{12, 0, 0}, {15, 0, 0}, {19, 0, 0},
		{21, 10 * time.Minute, 21},
		{40, 0, 0}, {80, 0, 0}, {90, 0, 0},
	} {
		found := s.look(one.minutes)
		if one.window == 0 && len(found) == 0 {
			continue
		}
		if len(found) != 1 || found[0].Window != one.window || found[0].Events != one.events {
			t.Errorf("after %d minutes: found %+v", one.minutes, found)
		}
	}
}

func TestAFindingThatNobodyHearsComesAgain(t *testing.T) {
	s := newStage(t)
	s.refused(5, 25)
	s.deaf = errors.New("the event transport is away")
	if err := s.detector.Look(t.Context(), now); !errors.Is(err, s.deaf) || !errors.Is(s.detector.Fault(), s.deaf) {
		t.Errorf("the detector says %v and %v", err, s.detector.Fault())
	}
	s.deaf = nil
	if found := s.look(1); len(found) != 1 {
		t.Errorf("found %+v", found)
	}
	if s.detector.Fault() != nil {
		t.Errorf("the fault stays: %v", s.detector.Fault())
	}
}

func TestWithoutTheStoreThereIsAFault(t *testing.T) {
	s := newStage(t)
	s.refused(5, 25)
	s.away = errors.New("the store is away")
	if err := s.detector.Look(t.Context(), now); !errors.Is(err, s.away) || len(s.heard) != 0 {
		t.Errorf("found %+v, error %v", s.heard, err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.detector.Run(ctx, time.Hour) }()
	for end := time.Now().Add(10 * time.Second); s.detector.Fault() == nil && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	stop()
	if err := <-ended; err != nil || !errors.Is(s.detector.Fault(), s.away) {
		t.Errorf("the comparison ends with %v, fault %v", err, s.detector.Fault())
	}
}
