// Tests of the comparison with stand-ins: what it goes through, and when it comes again.

package comparison_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/comparison"
)

// metadata stands in for the records: one generation, and what was asked about. It takes every "stray" for one.
type metadata struct {
	of      knowledge.Partition
	due     time.Time
	asked   []wire.ID
	counted int
	halted  bool
}

func (m *metadata) TakeComparison(_ context.Context, lease time.Duration) (*knowledge.Partition, error) {
	if time.Now().Before(m.due) {
		return nil, nil
	}
	m.due = time.Now().Add(lease)
	return &m.of, nil
}

func (m *metadata) EndComparison(ctx context.Context, _ knowledge.Partition, pause time.Duration) error {
	m.due = time.Now().Add(pause)
	return ctx.Err()
}

func (m *metadata) RemoveStrays(_ context.Context, ids []wire.ID) (count int, err error) {
	m.asked = append(m.asked, ids...)
	if slices.Contains(ids, "stray") {
		count = 1
	}
	return count, nil
}

func (m *metadata) Check(callctx.Call) *problem.Problem {
	if m.halted {
		return api.Catalogue.New("halted.halt")
	}
	return nil
}

// pages stands in for an index that gives one object at a time.
type pages struct {
	objects []wire.ID
	fault   error
}

func (p *pages) Objects(
	_ context.Context, _ knowledge.Partition, from wire.ID, _ int,
) (found []wire.ID, next wire.ID, err error) {
	if p.fault != nil {
		return nil, "", p.fault
	}
	place := max(0, slices.Index(p.objects, from))
	if place+1 < len(p.objects) {
		next = p.objects[place+1]
	}
	return p.objects[place : place+1], next, nil
}

// run compares for a time.
func run(t *testing.T, records *metadata, words, meaning *pages, during time.Duration) {
	t.Helper()
	service := &comparison.Service{
		Records: records, Words: words, Vectors: meaning, Gate: records, Problems: api.Catalogue,
		Log: slog.New(slog.DiscardHandler), Strays: func(count int) { records.counted += count },
	}
	ctx, end := context.WithCancel(t.Context())
	ended := make(chan error)
	go func() { ended <- service.Run(ctx) }()
	time.Sleep(during)
	synctest.Wait()
	end()
	if err := <-ended; err != nil {
		t.Errorf("the comparison ended with %v", err)
	}
}

func TestBothIndexesAreReadToTheEndOnceADay(t *testing.T) {
	words, meaning := &pages{objects: []wire.ID{"a", "stray", "c"}}, &pages{objects: []wire.ID{"c", "d"}}
	for model, once := range map[string][]wire.ID{
		"words/1": {"a", "stray", "c", "c", "d"}, "": {"a", "stray", "c"},
	} {
		synctest.Test(t, func(t *testing.T) {
			records := &metadata{of: knowledge.Partition{Area: "sales", Generation: 1, Model: model}}
			run(t, records, words, meaning, 23*time.Hour)
			if !slices.Equal(records.asked, once) || records.counted != 1 {
				t.Errorf("with the model %q it asked about %v and counted %d", model, records.asked, records.counted)
			}
			run(t, records, words, meaning, 2*time.Hour)
			if !slices.Equal(records.asked, slices.Concat(once, once)) {
				t.Errorf("on the next day with the model %q it has asked about %v", model, records.asked)
			}
		})
	}
}

func TestAComparisonThatFailsComesAgainSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		records := &metadata{of: knowledge.Partition{Area: "sales", Generation: 1}}
		words := &pages{objects: []wire.ID{"a"}, fault: api.Catalogue.New("unavailable.provider")}
		run(t, records, words, nil, time.Minute)
		words.fault = nil
		run(t, records, words, nil, 5*time.Minute)
		if len(records.asked) > 0 {
			t.Error("it has not waited")
		}
		run(t, records, words, nil, 5*time.Minute)
		if !slices.Equal(records.asked, words.objects) {
			t.Errorf("it asked about %v", records.asked)
		}
	})
}

func TestNothingIsComparedDuringAHalt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		records := &metadata{of: knowledge.Partition{Area: "sales", Generation: 1}, halted: true}
		words := &pages{objects: []wire.ID{"a"}}
		run(t, records, words, nil, time.Hour)
		if len(records.asked) > 0 || !records.due.IsZero() {
			t.Errorf("it asked about %v", records.asked)
		}
	})
}
