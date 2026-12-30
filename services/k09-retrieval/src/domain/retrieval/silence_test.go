// Tests of what an answer says about the sources, and of what it must not reveal.

package retrieval_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

func TestRightsMustBeFreshEnough(t *testing.T) {
	const none, live, mapped = 0, 1, 2
	for _, each := range []struct {
		class string
		kind  int
		age   time.Duration
		found bool
	}{
		{"public", none, 23 * time.Hour, true}, {"public", none, 25 * time.Hour, false},
		{"internal", none, 3 * time.Hour, true}, {"internal", none, 5 * time.Hour, false},
		{"internal", live, 3 * time.Hour, true}, {"internal", live, 5 * time.Hour, false},
		{"confidential", none, 50 * time.Minute, true}, {"confidential", none, 2 * time.Hour, false},
		{"confidential", live, time.Minute, false}, {"restricted", none, time.Minute, false},
		{"restricted", live, time.Minute, false}, {"confidential", mapped, 6 * 24 * time.Hour, true},
		{"confidential", mapped, 8 * 24 * time.Hour, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage := newArea()
			source := stage.addSource("graph")
			found := stage.add(t, source, "Trips are free.")
			source.DataClassDefault, source.Live = each.class, each.kind == live
			if each.kind == mapped {
				source.Mode, found.object.Rights, found.rights = knowledge.Mapped, 0, knowledge.Rights{}
			}
			time.Sleep(each.age)
			// The connector still reports, but it does not say until when it knows every change.
			stage.syncs[source.ID] = knowledge.Sync{LastFullSync: wire.Now(), Reported: time.Now()}
			result := stage.ask(t, func(question *retrieval.Question) { question.Mode = retrieval.OnlyIndex })
			if (len(result.Evidence) == 1) != each.found {
				t.Errorf("%+v: found %v", each, texts(result))
			}
			// Only a source that could have been asked is missing. Of the others nobody learns anything.
			asks := !each.found && each.kind == live
			if (result.Completeness == retrieval.Partial) != asks || (len(result.Missing) == 1) != asks {
				t.Errorf("%+v: %s, %v", each, result.Completeness, result.Missing)
			}
		})
	}
}

func TestACompleteReportKeepsRightsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		source := stage.addSource("graph")
		stage.add(t, source, "Trips are free.")
		time.Sleep(5 * time.Hour)
		stage.syncs[source.ID] = knowledge.Sync{
			LastFullSync: wire.Now(), CompleteUntil: wire.At(time.Now().Add(-time.Hour)), Reported: time.Now(),
		}
		if found := texts(stage.ask(t, nil)); len(found) != 1 {
			t.Errorf("found %v", found)
		}
	})
}

func TestCompletenessSpeaksAboutSources(t *testing.T) {
	const auto, index, live = retrieval.Auto, retrieval.OnlyIndex, retrieval.OnlyLive
	const complete, partial, unavailable = retrieval.Complete, retrieval.Partial, retrieval.Unavailable
	stopped := func(source *knowledge.Source, _ *knowledge.Sync) { source.Stopped = true }
	onlyLive := func(source *knowledge.Source, _ *knowledge.Sync) { source.Mode = knowledge.LiveOnly }
	alsoLive := func(source *knowledge.Source, _ *knowledge.Sync) { source.Live = true }
	mute := func(source *knowledge.Source, _ *knowledge.Sync) { source.Live, source.Standard = true, "files" }
	unfinished := func(_ *knowledge.Source, sync *knowledge.Sync) { sync.LastFullSync = wire.Timestamp{} }
	unheard := func(_ *knowledge.Source, sync *knowledge.Sync) { *sync = knowledge.Sync{} }
	silent := func(_ *knowledge.Source, sync *knowledge.Sync) { sync.Reported = time.Now().Add(-5 * time.Hour) }
	webdav := []string{"webdav"}
	for name, each := range map[string]struct {
		mode     retrieval.Mode
		change   func(source *knowledge.Source, sync *knowledge.Sync)
		fails    bool
		expected retrieval.Completeness
		missing  []string
	}{
		"both":                      {mode: auto, expected: complete},
		"the first sync goes on":    {auto, unfinished, false, partial, webdav},
		"one never reported":        {auto, unheard, false, partial, webdav},
		"one is silent":             {auto, silent, false, partial, webdav},
		"one is stopped":            {auto, stopped, false, complete, nil},
		"one only answers itself":   {auto, onlyLive, false, partial, webdav},
		"one could answer itself":   {auto, alsoLive, false, partial, webdav},
		"nobody can ask one":        {auto, mute, false, complete, nil},
		"the question wants no one": {index, alsoLive, false, complete, nil},
		"nor one that must":         {index, onlyLive, false, complete, nil},
		"only the sources":          {live, alsoLive, false, unavailable, nil},
		"nobody to ask":             {mode: live, expected: complete},
		"no index":                  {mode: auto, fails: true, expected: unavailable},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stage := newArea()
				stage.add(t, stage.addSource("graph"), "Trips are free.")
				second := stage.addSource("webdav")
				if each.change != nil {
					sync := stage.syncs[second.ID]
					each.change(second, &sync)
					stage.syncs[second.ID] = sync
				}
				if each.fails {
					stage.faults["search"] = errors.New("no index")
				}
				result := stage.ask(t, func(question *retrieval.Question) { question.Mode = each.mode })
				if result.Completeness != each.expected || !slices.Equal(result.Missing, each.missing) {
					t.Errorf("%s, missing are %v", result.Completeness, result.Missing)
				}
				searched := each.mode != live && !each.fails
				if (result.Searched == "fulltext") != searched || (len(result.Evidence) == 1) != searched {
					t.Errorf("searched %q, found %v", result.Searched, texts(result))
				}
			})
		})
	}
}

func TestAnAreaWithoutKnowledgeIsComplete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		if result := stage.ask(t, nil); result.Completeness != retrieval.Complete || stage.wanted != nil {
			t.Errorf("without a source: %+v", result)
		}
		stage.add(t, stage.addSource("graph"), "Trips are free.")
		statements := stage.ask(t, func(question *retrieval.Question) { question.OnlyStatements = true })
		if len(statements.Evidence) != 0 || statements.Completeness != retrieval.Complete || stage.wanted != nil {
			t.Errorf("among the statements: %+v", statements)
		}
	})
}

func TestNothingFoundAndNothingAllowedLookTheSame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		source := stage.addSource("graph")
		stage.takes = map[string]time.Duration{"search": 30 * time.Millisecond, "decide": 100 * time.Millisecond}
		ask := func() (*retrieval.Result, time.Duration) {
			began := time.Now()
			return stage.ask(t, nil), time.Since(began)
		}
		empty, first := ask()
		stage.denied = []*paper{stage.add(t, source, "Trips are free.")}
		denied, second := ask()
		if len(stage.asked) != 1 || !reflect.DeepEqual(empty, denied) {
			t.Errorf("nothing found: %+v, nothing allowed: %+v", empty, denied)
		}
		stage.takes["decide"] = 600 * time.Millisecond
		_, slow := ask()
		if first != 500*time.Millisecond || second != first || slow != time.Second {
			t.Errorf("the answers took %s, %s and %s", first, second, slow)
		}
	})
}

func TestASlowIndexIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage := newArea()
		stage.add(t, stage.addSource("graph"), "Trips are free.")
		stage.takes["search"] = 3 * time.Second
		began := time.Now()
		result := stage.ask(t, func(question *retrieval.Question) { question.Deadline = 400 })
		if result.Completeness != retrieval.Unavailable || time.Since(began) != 500*time.Millisecond {
			t.Errorf("%+v after %s", result, time.Since(began))
		}
	})
}
