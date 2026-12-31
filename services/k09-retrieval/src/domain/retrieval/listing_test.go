// Tests of the list of statements: whose statements are on it, in which order, and what it must not reveal.

package retrieval_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

func (l *library) NewestStatements(_ context.Context, wanted knowledge.Selection) (ids []wire.ID, err error) {
	for id, each := range l.statements {
		if each.Area == wanted.Area && slices.Contains(wanted.Spaces, each.Space) && !each.Erased() &&
			(wanted.Status == "" || each.Status == wanted.Status) && (wanted.Before == "" || id < wanted.Before) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids[:min(len(ids), wanted.Limit)], nil
}

// list returns the IDs of a page.
func (s *standIns) list(t *testing.T, wanted retrieval.Listing) []wire.ID {
	t.Helper()
	page, err := s.service().List(t.Context(), everybody, wanted)
	if err != nil {
		t.Fatal(err)
	}
	ids := []wire.ID{}
	for _, each := range page {
		ids = append(ids, each.ID)
	}
	return ids
}

func TestAPageDoesNotTellWhatIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, first := told(t)
		seen := []wire.ID{first.ID}
		// Three of four are hidden, and there are more of them than K09 reads at once.
		for index := range 420 {
			if made := stage.say("Trips.", stage.papers[0]); index%4 == 0 {
				seen = append(seen, made.ID)
			} else {
				stage.deny(made)
			}
		}
		slices.Sort(seen)
		slices.Reverse(seen)
		stage.takes["decide"] = 100 * time.Millisecond
		wanted, all := retrieval.Listing{Limit: 25}, []wire.ID{}
		for {
			began := time.Now()
			page := stage.list(t, wanted)
			if took := time.Since(began); took != 500*time.Millisecond {
				t.Errorf("a page took %s", took)
			}
			if len(page) != min(25, len(seen)-len(all)) {
				t.Fatalf("a page has %d statements after %d of %d", len(page), len(all), len(seen))
			}
			if len(page) == 0 {
				break
			}
			all = append(all, page...)
			wanted.After = page[len(page)-1]
		}
		if !slices.Equal(all, seen) || len(stage.proven) != len(seen) {
			t.Errorf("listed are %d of %d, proven %d", len(all), len(seen), len(stage.proven))
		}
	})
}

func TestWhichStatementsAreListed(t *testing.T) {
	type change = func(stage *standIns, made *knowledge.Statement, wanted *retrieval.Listing)
	for name, each := range map[string]struct {
		change change
		listed bool
	}{
		"any": {func(*standIns, *knowledge.Statement, *retrieval.Listing) {}, true},
		"a rejected one": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Listing) {
			made.Status = knowledge.Rejected
		}, true},
		"one that is not valid yet": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Listing) {
			made.ValidFrom = time.Now().Add(time.Hour)
		}, true},
		"one of the space": {func(_ *standIns, _ *knowledge.Statement, wanted *retrieval.Listing) {
			wanted.Space = "handbook"
		}, true},
		"one of another space": {func(_ *standIns, _ *knowledge.Statement, wanted *retrieval.Listing) {
			wanted.Space = "team"
		}, false},
		"one of an unknown space": {func(_ *standIns, _ *knowledge.Statement, wanted *retrieval.Listing) {
			wanted.Space = "nowhere"
		}, false},
		"one with another status": {func(_ *standIns, _ *knowledge.Statement, wanted *retrieval.Listing) {
			wanted.Status = knowledge.Reviewed
		}, false},
		"one of another area": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Listing) {
			made.Area = "legal"
		}, false},
		"one without its text": {func(_ *standIns, made *knowledge.Statement, _ *retrieval.Listing) {
			made.Text = keys.Sealed{}
		}, false},
		"one that K03 denies": {func(stage *standIns, made *knowledge.Statement, _ *retrieval.Listing) {
			stage.deny(*made)
		}, false},
		"one on a higher class": {func(stage *standIns, _ *knowledge.Statement, _ *retrieval.Listing) {
			stage.sources[0].DataClassDefault = "restricted"
		}, false},
		"one from before": {func(_ *standIns, made *knowledge.Statement, wanted *retrieval.Listing) {
			wanted.After = made.ID
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stage, made := told(t)
				wanted := retrieval.Listing{Limit: 10}
				each.change(stage, &made, &wanted)
				stage.statements[made.ID] = made
				began := time.Now()
				if found := stage.list(t, wanted); slices.Contains(found, made.ID) != each.listed || len(found) > 1 {
					t.Errorf("listed are %v", found)
				}
				if took := time.Since(began); took != 500*time.Millisecond {
					t.Errorf("the list took %s", took)
				}
			})
		})
	}
}

func TestAListedStatementIsTheWholeStatement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, made := told(t)
		open, hidden := stage.say("Else.", stage.papers[0]), stage.say("Nobody knows.", stage.papers[0])
		stage.deny(hidden)
		open.Space = "team"
		stage.statements[open.ID] = open
		visible := knowledge.Relation{Kind: knowledge.Related, Statement: open.ID}
		made.Relations = []knowledge.Relation{{Kind: knowledge.Contradicts, Statement: hidden.ID}, visible}
		made.Status = knowledge.Reviewed
		made.Review = &knowledge.Review{By: "p-2", At: made.Created, Justification: seal("Yes.", made.ReasonPlace())}
		stage.statements[made.ID] = made
		reading, err := stage.service().Statement(t.Context(), everybody, made.ID)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := stage.service().Show(t.Context(), reading, made)
		if err != nil {
			t.Fatal(err)
		}
		page, err := stage.service().List(t.Context(), everybody, retrieval.Listing{Space: "handbook", Limit: 10})
		if err != nil || len(page) != 1 || !reflect.DeepEqual(page[0], *expected) {
			t.Fatalf("listed is %+v, %v, expected %+v", page, err, expected)
		}
		if !slices.Equal(page[0].Relations, []knowledge.Relation{visible}) {
			t.Errorf("its relations are %+v", page[0].Relations)
		}
	})
}

func TestASearchAmongStatements(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, first := told(t)
		made := []knowledge.Statement{first}
		for _, text := range []string{"Hidden.", "Rejected.", "Second.", "Third."} {
			made = append(made, stage.say(text, stage.papers[0]))
		}
		stage.deny(made[1])
		made[2].Status = knowledge.Rejected
		stage.statements[made[2].ID] = made[2]
		// The index finds what was written first at first, and with it the item.
		best := []wire.ID{made[0].ID, made[3].ID, made[4].ID}
		wanted := retrieval.Listing{About: "trips", Limit: 2}
		if page := stage.list(t, wanted); !slices.Equal(page, best[:2]) || len(stage.wanted.Sources) != 0 {
			t.Errorf("the first page is %v, asked was %+v", page, stage.wanted)
		}
		wanted.After = best[1]
		if page := stage.list(t, wanted); !slices.Equal(page, best[2:]) {
			t.Errorf("the second page is %v", page)
		}
		wanted.After = best[2]
		if page := stage.list(t, wanted); len(page) != 0 {
			t.Errorf("the last page is %v", page)
		}
		// Nobody learns from an answer whether there is such a statement.
		var refusals []string
		for _, after := range []wire.ID{made[1].ID, made[2].ID, wire.NewID()} {
			began := time.Now()
			wanted.After = after
			_, err := stage.service().List(t.Context(), everybody, wanted)
			if err == nil || time.Since(began) != 500*time.Millisecond {
				t.Fatalf("after %s: %v after %s", after, err, time.Since(began))
			}
			refusals = append(refusals, problems.From(err).Code+" "+problems.From(err).Detail)
		}
		if len(slices.Compact(slices.Clone(refusals))) != 1 || refusals[0][:19] != "k09.invalid.request" {
			t.Errorf("the refusals are %q", refusals)
		}
		stage.faults["search"] = problems.New("unavailable.provider")
		_, err := stage.service().List(t.Context(), everybody, retrieval.Listing{About: "trips", Limit: 2})
		if err == nil || problems.From(err).Code != "k09.unavailable.provider" {
			t.Errorf("without the index: %v", err)
		}
	})
}

func TestAPageThatEndsMeanwhileIsNotTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stage, made := told(t)
		ids := []wire.ID{made.ID, stage.say("Else.", stage.papers[0]).ID}
		slices.Sort(ids)
		stage.meanwhile = func() {
			newest := stage.statements[ids[1]]
			newest.Status = knowledge.Invalid
			stage.statements[ids[1]] = newest
		}
		page := stage.list(t, retrieval.Listing{Status: knowledge.Proposal, Limit: 1})
		if !slices.Equal(page, ids[:1]) || len(stage.proven) != 1 {
			t.Errorf("listed are %v of %v, proven %+v", page, ids, stage.proven)
		}
	})
}

func TestThereIsNoListInsteadOfAnError(t *testing.T) {
	for _, step := range []string{"decide", "prove", "sources", "classes"} {
		synctest.Test(t, func(t *testing.T) {
			stage, _ := told(t)
			stage.faults[step] = problems.New("halted.provider")
			page, err := stage.service().List(t.Context(), everybody, retrieval.Listing{Limit: 10})
			if page != nil || err == nil || problems.From(err).Code != "k09.halted.provider" {
				t.Errorf("%s: %+v, %v", step, page, err)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		stage, _ := told(t)
		stage.takes["decide"] = time.Second
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		page, err := stage.service().List(ctx, everybody, retrieval.Listing{Limit: 10})
		if page != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("after the deadline: %+v, %v", page, err)
		}
	})
}
