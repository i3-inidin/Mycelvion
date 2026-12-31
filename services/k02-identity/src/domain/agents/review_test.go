package agents_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

func TestWhoReviewsAnAgent(t *testing.T) {
	for name, test := range map[string]struct {
		by       wire.Pseudonym
		entitled agents.Action
		kind     agents.ReviewKind
		expected string
	}{
		"the owner about who oversees it":   {owner, "", agents.Qualification, ""},
		"somebody about themselves":         {overseer, "", agents.Qualification, "forbidden.denied"},
		"an administrator":                  {other, agents.Manage, agents.Qualification, ""},
		"the responsible person":            {overseer, "", agents.Oversight, ""},
		"the owner about its work":          {owner, "", agents.Oversight, ""},
		"an administrator about its work":   {other, agents.Manage, agents.Oversight, ""},
		"somebody who may only see it":      {other, agents.Read, agents.Oversight, "denied"},
		"somebody else about who oversees":  {other, "", agents.Qualification, "denied"},
		"a person who has left the company": {gone, "", agents.Oversight, "denied"},
	} {
		bench := newBench(t)
		bench.keep()
		bench.entitled = []agents.Action{test.entitled}
		review, err := bench.Review(t.Context(), book{bench}, as(test.by), agent,
			agents.Finding{Kind: test.kind, Result: agents.Passed})
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		kept, recorded := len(bench.reviews) == 1, slices.Equal(bench.happened, []string{"review"})
		if kept != (err == nil) || recorded != kept {
			t.Errorf("%s: kept %v, recorded %v", name, bench.reviews, bench.happened)
		}
		if err == nil && (review.Reviewer != test.by || review.Agent != agent || review.Evidence.Sequence != 1) {
			t.Errorf("%s: review %+v", name, review)
		}
	}
}

func TestWhenTheNextReviewIsDue(t *testing.T) {
	in := func(after time.Duration) wire.Timestamp { return wire.At(time.Now().Add(after)) }
	for name, test := range map[string]struct {
		result   agents.Result
		due      wire.Timestamp
		after    time.Duration
		expected string
	}{
		"passed":                   {agents.Passed, wire.Timestamp{}, 90 * day, ""},
		"passed for a month":       {agents.Passed, in(30 * day), 30 * day, ""},
		"conditions":               {agents.Conditions, in(7 * day), 7 * day, ""},
		"failed":                   {agents.Failed, wire.Timestamp{}, 0, ""},
		"later than the area asks": {agents.Passed, in(91 * day), 0, "invalid.agent"},
		"in the past":              {agents.Conditions, in(-day), 0, "invalid.agent"},
		"failed until next month":  {agents.Failed, in(30 * day), 0, "invalid.agent"},
	} {
		for _, kind := range []agents.ReviewKind{agents.Qualification, agents.Oversight} {
			bench := newBench(t)
			bench.keep()
			review, err := bench.Review(t.Context(), book{bench}, as(owner), agent,
				agents.Finding{Kind: kind, Result: test.result, Due: test.due})
			if said(err) != test.expected {
				t.Errorf("%s, %s: %v", name, kind, err)
			}
			if err != nil {
				continue
			}
			kept := bench.kept[agent]
			due, untouched := kept.Qualification, kept.Oversight
			if kind == agents.Oversight {
				due, untouched = untouched, due
			}
			if time.Until(due.Time).Round(time.Hour) != test.after || time.Until(untouched.Time) < 39*day {
				t.Errorf("%s, %s: due %s, the other one %s", name, kind, due, untouched)
			}
			if review.Due.IsZero() != (test.result == agents.Failed) {
				t.Errorf("%s, %s: the review says %s", name, kind, review.Due)
			}
		}
	}
}

func TestAfterAFailedReviewNothingGoesOn(t *testing.T) {
	bench := newBench(t)
	bench.keep()
	failed := agents.Finding{Kind: agents.Oversight, Result: agents.Failed}
	if _, err := bench.Review(t.Context(), book{bench}, as(overseer), agent, failed); err != nil {
		t.Fatal(err)
	}
	if state := bench.kept[agent].State; state != agents.Suspended {
		t.Errorf("the agent is %s", state)
	}
	if !slices.Equal(bench.happened, []string{"review", "suspended review_failed"}) {
		t.Errorf("recorded %v", bench.happened)
	}
	if _, err := bench.change(owner, agents.Change{State: agents.Active}); said(err) != "conflict.state" {
		t.Errorf("the agent works again: %v", err)
	}
	passed := agents.Finding{Kind: agents.Oversight, Result: agents.Passed}
	if _, err := bench.Review(t.Context(), book{bench}, as(owner), agent, passed); err != nil {
		t.Fatal(err)
	}
	if _, err := bench.change(owner, agents.Change{State: agents.Active}); err != nil {
		t.Errorf("after a new review: %v", err)
	}
}

func TestWhatCanBeReviewed(t *testing.T) {
	for name, test := range map[string]struct {
		state    agents.State
		kind     agents.ReviewKind
		expected string
	}{
		"a draft":             {agents.Draft, agents.Qualification, ""},
		"the work of a draft": {agents.Draft, agents.Oversight, "conflict.state"},
		"after the end":       {agents.Retired, agents.Qualification, "conflict.state"},
	} {
		bench := newBench(t)
		bench.keep(func(kept *agents.Definition) { kept.State, kept.Oversight = test.state, wire.Timestamp{} })
		_, err := bench.Review(t.Context(), book{bench}, as(owner), agent,
			agents.Finding{Kind: test.kind, Result: agents.Passed})
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
	}
}
