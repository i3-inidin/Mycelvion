// What versions in shadow mode would have answered (K03 LLD 5.2). This happens behind the engine: no
// answer waits for it, and a question is left out when there is too much to do.

package decision

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	// maxWaiting is how many resources wait to be compared. It bounds the memory as well, because
	// their questions are kept that long.
	maxWaiting = 2000
	// maxComparing is the time for one question. Only K02 can take long: a version in shadow mode can
	// look for people the rules in force did not look for.
	maxComparing = 2 * time.Second
)

// Shadow is a version of a policy set that is asked beside the rules in force, without any effect.
type Shadow interface {
	// Rules returns those of the area with this version in force.
	Rules() *policy.Combination
	// Count adds what the version has answered to a question.
	Count(comparison Comparison)
}

// Shadows knows the versions in shadow mode.
type Shadows interface {
	// Beside returns the versions of an area that can be compared with its rules in force. The name of
	// these rules makes sure that every difference comes from the version.
	Beside(area wire.Area, inForce string) []Shadow
}

// Comparison counts what a version in shadow mode has answered, one for every resource.
type Comparison struct {
	Compared int
	// Skipped were left out, so the version did not answer.
	Skipped int
	// Changed counts the answers that differ from those of the rules in force.
	Changed map[Change]int
}

// Change is a kind of difference.
type Change struct {
	// Allowed is the answer of the version.
	Allowed bool
	Action  string
	// Rule makes the difference: it permits or forbids with the version, or it forbade without it. It
	// is empty when nothing permits any more. Several rules can stand behind one answer.
	Rule string
}

// Add adds the numbers of another comparison.
func (c *Comparison) Add(other Comparison) {
	c.Compared += other.Compared
	c.Skipped += other.Skipped
	if c.Changed == nil {
		c.Changed = map[Change]int{}
	}
	for change, count := range other.Changed {
		c.Changed[change] += count
	}
}

// Comparer asks the versions in shadow mode what the engine has asked the rules in force.
type Comparer struct {
	shadows Shadows
	facts   Facts
	queue   chan judged
	// waiting is the number of resources in the queue and under way.
	waiting atomic.Int64
}

// judged is a question the rules in force have answered, at least for the resources in these places.
type judged struct {
	trial   *trial
	places  []int
	shadows []Shadow
}

// NewComparer returns a comparer. Its work is done by Run.
func NewComparer(shadows Shadows, facts Facts) *Comparer {
	return &Comparer{shadows: shadows, facts: facts, queue: make(chan judged, maxWaiting)}
}

// Run compares one question after the other until the unit ends.
func (c *Comparer) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case next := <-c.queue:
			for _, shadow := range next.shadows {
				shadow.Count(c.compare(ctx, next, shadow.Rules()))
			}
			c.waiting.Add(-int64(len(next.places)))
		}
	}
}

// take keeps an answered question for Run if there is something to compare. It never waits, and the
// engine does not use the question any more.
func (c *Comparer) take(t *trial) {
	shadows := c.shadows.Beside(t.call.Token.Area, t.rules.Version)
	places := t.judged()
	if len(shadows) == 0 || len(places) == 0 {
		return
	}
	if c.waiting.Add(int64(len(places))) > maxWaiting {
		c.waiting.Add(-int64(len(places)))
		for _, shadow := range shadows {
			shadow.Count(Comparison{Skipped: len(places)})
		}
		return
	}
	// There is room: every question in the queue has at least one resource.
	c.queue <- judged{t, places, shadows}
}

// compare returns what other rules answer where the rules in force have decided.
func (c *Comparer) compare(ctx context.Context, asked judged, rules *policy.Combination) Comparison {
	call := asked.trial.call
	call.Deadline = time.Now().Add(maxComparing)
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	t := *asked.trial
	t.rules, t.findings = rules, slices.Clone(t.findings)
	for _, place := range asked.places {
		t.findings[place] = Finding{}
	}
	if _, err := t.ask(ctx, c.facts); err != nil {
		return Comparison{Skipped: len(asked.places)}
	}
	made := Comparison{Compared: len(asked.places), Changed: map[Change]int{}}
	for _, place := range asked.places {
		before, after := asked.trial.findings[place], t.findings[place]
		if before.Allowed == after.Allowed {
			continue
		}
		behind := after.Rules
		if after.Allowed && len(before.Rules) > 0 {
			behind = before.Rules
		}
		if len(behind) == 0 {
			behind = []string{""}
		}
		for _, rule := range behind {
			made.Changed[Change{Allowed: after.Allowed, Action: t.question.Action, Rule: rule}]++
		}
	}
	return made
}
