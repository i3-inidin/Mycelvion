// Stand-ins for what the vectors need besides: the passages in force, both indexes and the model gateway.

package derivation_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// catalogues has the data classes that these tests need.
const catalogues = `{"version": "1", "data_classes": [
	{"id": "internal", "rank": 1, "max_rights_age": "PT4H", "live_check": "never"},
	{"id": "confidential", "rank": 2, "max_rights_age": "PT1H", "live_check": "when_available"}
], "label_mapping": {"default_without_label": "confidential"}}`

// described is what people see of the item.
var described = knowledge.Description{Title: "Rules"}

// meaning is what these stand-ins share.
type meaning struct {
	source   knowledge.Source
	in       knowledge.Partition
	passages []knowledge.KnownPassage
	entries  map[wire.ID]knowledge.Entry
	// vectors are the passages that have one, and texts what the gateway got.
	vectors map[wire.ID]bool
	texts   []string
	calls   []callctx.Call
	// refused are the classes for which there is no model.
	refused []string
	// statement is the one that has to be published.
	statement knowledge.Statement
	// answering happens while the gateway makes vectors.
	answering func(ctx context.Context)
}

type (
	vectors struct{ *standIns }
	models  struct{ *standIns }
	classes struct{ *standIns }
)

// newPassages returns an item with passages in force that have no vectors yet. The first two make up a
// short item, and only the tests of long ones need more.
func newPassages(t *testing.T, count int) *standIns {
	t.Helper()
	parts := newParts()
	parts.kind, parts.queue[0].Work = knowledge.Embed, knowledge.Embed
	name, err := described.Hash()
	if err != nil {
		t.Fatal(err)
	}
	parts.object.Described = name
	parts.meaning = meaning{
		in: knowledge.Partition{Area: "sales", Generation: 1}, entries: map[wire.ID]knowledge.Entry{},
		vectors: map[wire.ID]bool{}, answering: func(context.Context) {},
		source: knowledge.Source{Settings: knowledge.Settings{DataClassDefault: "internal"}},
	}
	for position := range count {
		passage := knowledge.Passage{
			ID: wire.ID(fmt.Sprintf("p%d", position+1)), Object: parts.object.ID, Revision: 3, Position: position,
			Path: "Trips", Text: fmt.Sprintf("Sentence %d.", position+1),
		}
		hash, err := passage.Hash()
		if err != nil {
			t.Fatal(err)
		}
		parts.entries[passage.ID] = knowledge.Entry{Passage: passage, Described: described}
		parts.passages = append(parts.passages, knowledge.KnownPassage{Passage: passage, Hash: hash, Current: true})
	}
	return parts
}

// names returns the IDs of passages for a step.
func names(passages []wire.ID) string {
	switch {
	case len(passages) == 0:
		return "nothing"
	case len(passages) > 3:
		return fmt.Sprint(len(passages))
	}
	var all []string
	for _, each := range passages {
		all = append(all, string(each))
	}
	return strings.Join(all, " ")
}

func (r records) Source(context.Context, wire.ID) (*knowledge.Source, error) { return &r.source, nil }

func (r records) Partition(context.Context, wire.Area) (knowledge.Partition, error) { return r.in, nil }

func (r records) Current(context.Context, knowledge.Partition, wire.ID) ([]knowledge.KnownPassage, error) {
	return slices.Clone(r.passages), nil
}

func (r records) Derivatives(context.Context, wire.ID) ([]knowledge.Derivative, error) {
	return []knowledge.Derivative{{
		Kind: knowledge.FulltextIndex, Partition: knowledge.Partition{Area: "sales", Generation: 1}, Complete: true,
		Inputs: []knowledge.Input{{Object: r.revision.Object, Revision: r.revision.Number}},
	}}, nil
}

func (r records) ChooseModel(_ context.Context, in knowledge.Partition) (knowledge.Partition, error) {
	if err := r.note("choose", in.Model, in.Dimensions); err != nil {
		return in, err
	}
	r.in = in
	return in, nil
}

func (r records) SaveVectors(
	_ context.Context, _ knowledge.Partition, _ wire.ID, made *knowledge.Derivative,
) error {
	r.saved = made
	return r.note("save vectors")
}

func (i index) Entries(
	_ context.Context, _ knowledge.Partition, passages []wire.ID,
) (map[wire.ID]knowledge.Entry, error) {
	return i.entries, i.note("read entries", names(passages))
}

func (v vectors) Known(
	_ context.Context, _ knowledge.Partition, passages []wire.ID, name wire.Hash,
) (map[wire.ID]bool, error) {
	if name != v.object.Described {
		return nil, fmt.Errorf("the title %s", name)
	}
	return v.vectors, v.note("known", names(passages))
}

func (v vectors) Put(_ context.Context, _ knowledge.Partition, entries []knowledge.Entry, made [][]float32) error {
	if err := v.note("add", len(entries), "of", len(made)); err != nil {
		return err
	}
	for _, entry := range entries {
		v.vectors[entry.Passage.ID] = true
	}
	return nil
}

func (v vectors) Keep(_ context.Context, in knowledge.Partition, _ wire.ID, passages []wire.ID) error {
	return v.note("keep", names(passages), "in", in.Generation)
}

func (m models) Embed(ctx context.Context, model, class string, texts []string) (*knowledge.Vectors, error) {
	if model == "" {
		model = "any"
	}
	call, _ := callctx.From(ctx)
	m.calls, m.texts = append(m.calls, call), append(m.texts, texts...)
	m.answering(ctx)
	if err := m.note("ask", model, class, len(texts)); err != nil {
		return nil, err
	}
	if slices.Contains(m.refused, class) {
		return nil, problems.New("forbidden.denied")
	}
	return &knowledge.Vectors{Model: "words/1", Each: slices.Repeat([][]float32{{1, 2}}, len(texts))}, nil
}

func (classes) Catalogue() (*catalogue.Catalogue, error) { return catalogue.Read([]byte(catalogues)) }
