package index

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

func TestASearchFindsWhatAQuerySelects(t *testing.T) {
	const run, other = "0193c1a2-0000-7000-8000-000000000000", "0193c1a2-0000-7000-8000-000000000001"
	index, start := open(t, 1), wire.At(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	at := func(minutes int) wire.Timestamp { return wire.At(start.Add(time.Duration(minutes) * time.Minute)) }
	entries := placed(0, "a", "b", "c", "d", "e", "f")
	for minutes := range entries {
		entries[minutes].Entry.Time = at(minutes)
	}
	entries[1].Entry.Run, entries[4].Entry.Run = other, other
	entries[2].Entry.Source, entries[4].Entry.Source = "spiffe://test/k09", "spiffe://test/k09"
	entries[3].Entry.Type, entries[4].Entry.Type = "f.answer", "f.answer"
	entries[0].Entry.Area, entries[4].Entry.Area = "sales", "sales"
	if err := index.Reserve(t.Context(), entries); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		query    chain.Query
		expected []uint64
	}{
		"everything":    {chain.Query{}, []uint64{0, 1, 2, 3, 4}},
		"source":        {chain.Query{Source: source}, []uint64{0, 1, 3}},
		"run":           {chain.Query{Run: run}, []uint64{0, 2, 3}},
		"type":          {chain.Query{Type: "f.answer"}, []uint64{3, 4}},
		"area":          {chain.Query{Area: "sales"}, []uint64{0, 4}},
		"from":          {chain.Query{From: at(3)}, []uint64{3, 4}},
		"to":            {chain.Query{To: at(3)}, []uint64{0, 1, 2}},
		"later entries": {chain.Query{First: 2}, []uint64{2, 3, 4}},
		"number":        {chain.Query{Limit: 2}, []uint64{0, 1}},
		"all together": {chain.Query{
			Source: "spiffe://test/k09", Run: other, Type: "f.answer", Area: "sales", From: at(4), To: at(5),
			First: 4, Limit: 1,
		}, []uint64{4}},
		"nothing":           {chain.Query{Type: "f.model"}, nil},
		"not a part of SQL": {chain.Query{Type: "f.answer' OR 'a' = 'a"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if test.query.Limit == 0 {
				test.query.Limit = 100
			}
			// The last entry is in the index, but not confirmed yet.
			found, err := index.Search(t.Context(), 5, test.query)
			if err != nil {
				t.Fatal(err)
			}
			var sequences []uint64
			for _, place := range found {
				sequences = append(sequences, place.Sequence)
				wanted := entries[place.Sequence]
				if place.Leaf != wanted.Leaf || !place.Time.Equal(wanted.Entry.Time.Time) {
					t.Errorf("place %+v", place)
				}
			}
			if !slices.Equal(sequences, test.expected) {
				t.Errorf("found %v, expected %v", sequences, test.expected)
			}
		})
	}
}

// An answer from an index that lacks entries would look complete.
func TestAnIndexWithAGapIsNeitherSearchedNorExtended(t *testing.T) {
	index := open(t, 1)
	if err := index.Reserve(t.Context(), placed(0, "a", "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Search(t.Context(), 3, chain.Query{Limit: 1}); !errors.Is(err, chain.ErrIncomplete) {
		t.Errorf("search: %v", err)
	}
	if err := index.Reserve(t.Context(), placed(3, "d")); !errors.Is(err, chain.ErrIncomplete) {
		t.Errorf("the round after the gap: %v", err)
	}
	if found := size(t, index); found != 2 {
		t.Errorf("%d entries", found)
	}
	if err := index.Reserve(t.Context(), placed(2, "c")); err != nil {
		t.Error(err)
	}
}
