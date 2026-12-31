// Tests of statements on their way into the indexes.

package derivation_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// published are the steps by which the first statement of an area gets into both indexes.
var published = []string{
	"open Trips are fun.", "put 1", "ask any confidential 1", "choose words/1 2", "ask words/1 internal 1",
	"add 1 of 1", "finish publish",
}

type sealed struct{ *standIns }

func (s sealed) Open(_ context.Context, value keys.Sealed, _ string) ([]byte, error) {
	return value.Data, s.note("open", string(value.Data))
}

func (r records) Sources(context.Context, wire.Area) ([]knowledge.Source, error) {
	return []knowledge.Source{r.source}, nil
}

func (r records) Statements(context.Context, []wire.ID) (map[wire.ID]knowledge.Statement, error) {
	return map[wire.ID]knowledge.Statement{r.statement.ID: r.statement}, nil
}

func (r records) Marks(context.Context, []wire.ID) (map[wire.ID]knowledge.Mark, error) {
	return map[wire.ID]knowledge.Mark{r.object.ID: {Source: r.source.ID, Label: r.object.Label}}, nil
}

// newStatement returns a statement about an item, and the work that its author left.
func newStatement(t *testing.T) *standIns {
	t.Helper()
	parts := newPassages(t, 0)
	parts.source.ID = parts.object.Source
	parts.statement = knowledge.Statement{
		ID: wire.NewID(), Area: "sales", Space: "handbook", Status: knowledge.Proposal,
		Text: keys.Sealed{Data: []byte("Trips are fun.")}, Sources: []knowledge.Support{{Object: parts.object.ID}},
	}
	parts.kind = knowledge.Publish
	parts.queue[0].Job = knowledge.Job{Work: knowledge.Publish, Object: parts.statement.ID, Revision: 1}
	return parts
}

func TestAStatementGetsIntoBothIndexes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newStatement(t)
		parts.work(t, time.Second)
		parts.expect(t, published...)
		if parts.texts[1] != "Trips are fun." || !parts.vectors[parts.statement.ID] {
			t.Errorf("the model has got %q, vectors have %v", parts.texts, parts.vectors)
		}
	})
}

func TestAStatementThatHasEndedIsNotPublished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ended, gone := newStatement(t), newStatement(t)
		ended.statement.Status, gone.statement.ID = knowledge.Rejected, wire.NewID()
		for _, parts := range []*standIns{ended, gone} {
			parts.work(t, time.Second)
			parts.expect(t, "finish publish")
		}
	})
}

func TestStatementsWaitForWhatIsMissing(t *testing.T) {
	for place, step := range []string{"open", "put", "ask", "choose", "", "add"} {
		if step == "" {
			continue
		}
		synctest.Test(t, func(t *testing.T) {
			parts := newStatement(t)
			parts.faults[step] = problems.New("unavailable.provider")
			parts.work(t, 4*time.Second)
			parts.expect(t, published[:place+1]...)
			parts.faults[step] = nil
			parts.work(t, 6*time.Second)
			if last := parts.steps[len(parts.steps)-1]; last != "finish publish" || !parts.setbacks[0].Excused {
				t.Errorf("%s: the last step is %s, setbacks %+v", step, last, parts.setbacks)
			}
		})
	}
}

func TestAStatementWithoutAModelIsFoundByItsWords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		refused, unknown := newStatement(t), newStatement(t)
		refused.refused, unknown.object.Label = []string{"internal"}, "Secretive"
		for parts, steps := range map[*standIns]int{refused: 5, unknown: 4} {
			parts.work(t, time.Second)
			parts.expect(t, published[:steps]...)
			if !slices.ContainsFunc(parts.setbacks, func(each knowledge.Setback) bool {
				return each.Excused && each.Pause == 24*time.Hour
			}) {
				t.Errorf("setbacks %+v", parts.setbacks)
			}
		}
	})
}
