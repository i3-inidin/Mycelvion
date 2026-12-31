// Tests of what becomes of kept answers when K09 does not know what they rest on (K05 LLD 3.4).

package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// lacking begins the notice about originals and statements that K09 does not know.
const lacking = "sources unknown to K09"

// answered starts a unit with one answer, which has a claim about each of two originals.
func answered(t *testing.T) (made *stage, id, train, early wire.ID) {
	t.Helper()
	made = startWith(t, comparing)
	first, second := standin.Original("Take the train."), standin.Original("Book early.")
	made.knowledge.Release(first, second)
	made.models.Set(standin.Draft, both)
	_, id = made.ask("", question)
	return made, id, first.Anchor.Object, second.Anchor.Object
}

// withholds waits until so many claims of an answer are held back.
func (s *stage) withholds(id wire.ID, claims int) {
	s.t.Helper()
	s.wait("claims that are held back", func() bool { return s.kept(id).WithheldClaims == claims })
}

// tells checks the last entry about a conversation: claims are held back, or given back.
func (s *stage) tells(id wire.ID, change string, claims int, sources ...wire.ID) {
	s.t.Helper()
	fields := s.written("k05.conversation", "")
	named, _ := fields["originals"].([]any)
	var originals []wire.ID
	for _, each := range named {
		text, _ := each.(string)
		originals = append(originals, wire.ID(text))
	}
	slices.Sort(originals)
	slices.Sort(sources)
	if fields["conversation"] != string(id) || fields["change"] != change || fields["claims"] != float64(claims) ||
		!slices.Equal(originals, sources) {
		s.t.Errorf("the entry says %v", fields)
	}
}

// K09 starts with an empty database, and gets its own back later.
func TestAnEmptyK09TakesNothingFromAnswers(t *testing.T) {
	t.Parallel()
	stage, id, train, early := answered(t)
	before := stage.kept(id)
	stage.knowledge.Blank(true)
	stage.withholds(id, 2)
	left := stage.kept(id)
	if len(left.Claims) != 0 || left.RemovedClaims != 0 || left.Status != "" || left.Question != question {
		t.Errorf("the answer is %+v", left)
	}
	stage.tells(id, "claims_withheld", 2, train, early)
	stage.wait("the notice", func() bool {
		notice := stage.notice(lacking)
		return notice != nil && strings.Contains(notice.Error(), "2 originals or statements in 1 answers")
	})
	stage.knowledge.Blank(false)
	stage.withholds(id, 0)
	if after := stage.kept(id); !reflect.DeepEqual(after, before) {
		t.Errorf("the answer is %+v, not %+v", after, before)
	}
	stage.tells(id, "claims_given_back", 2, train, early)
	stage.wait("the end of the notice", func() bool { return stage.notice(lacking) == nil })
}

func TestAHeldBackClaimGoesWithItsOriginal(t *testing.T) {
	t.Parallel()
	stage, id, train, _ := answered(t)
	stage.knowledge.Stand("unknown", train)
	stage.withholds(id, 1)
	stage.knowledge.Stand("deleted", train)
	stage.loses(id)
	left := stage.kept(id)
	if left.WithheldClaims != 0 || len(left.Claims) != 1 || left.Claims[0].Text != "Book early." {
		t.Errorf("the answer is %+v", left)
	}
	stage.proves(id, train, "source_deleted")
	stage.wait("the end of the notice", func() bool { return stage.notice(lacking) == nil })
}

// The second question is about the first answer, and wants its sources again.
func TestHeldBackClaimsDoNotReachTheNextQuestion(t *testing.T) {
	t.Parallel()
	stage, id, train, early := answered(t)
	stage.knowledge.Stand("unknown", train)
	stage.withholds(id, 1)
	stage.models.Set(standin.Plan, func(standin.Order) standin.Reply {
		return standin.JSON(map[string]any{
			"question": "How do I travel, in short?", "queries": []string{"travel"}, "task": "answer",
			"data_class": "internal", "earlier_sources": true, "remember": []string{},
		})
	})
	stage.knowledge.Find(func(standin.Search) standin.Hits { return standin.Hits{} })
	answer, _ := stage.ask(id, "Shorter, please.")
	if len(answer.Claims) != 1 || answer.Claims[0].Citations[0].Original != early {
		t.Errorf("the answer is %+v", answer)
	}
	for _, kind := range []standin.Kind{standin.Plan, standin.Draft} {
		orders := stage.models.Orders(kind)
		seen := orders[len(orders)-1].Context
		has := func(text string) bool {
			return slices.ContainsFunc(seen, func(each standin.Material) bool {
				return strings.Contains(each.Text, text)
			})
		}
		if !has("Book early.") || has("Take the train.") {
			t.Errorf("for %s the model sees %+v", kind, seen)
		}
	}
}

// The next comparison would be an hour later. A log that has become shorter says that K09 was restored.
func TestARestoredK09IsComparedWithAtOnce(t *testing.T) {
	t.Parallel()
	stage := startWith(t, quick)
	train := standin.Original("Take the train.")
	stage.knowledge.Release(train)
	_, id := stage.ask("", question)
	stage.knowledge.Delete(wire.NewID())
	stage.wait("the deletion", func() bool { return stage.count("SELECT reached FROM deletion_log") == 1 })
	stage.knowledge.Restore()
	stage.withholds(id, 1)
	stage.tells(id, "claims_withheld", 1, train.Anchor.Object)
}
