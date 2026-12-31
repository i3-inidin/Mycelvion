// The search by meaning.

package vectors

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Search returns the entries whose vectors are nearest to that of the question, the nearest first. There is
// always a nearest one, however little it has to do with the question.
func (i *Index) Search(
	ctx context.Context, in knowledge.Partition, wanted knowledge.Question,
) ([]knowledge.Entry, error) {
	type match struct {
		ID      wire.ID `json:"id"`
		Score   float64 `json:"score"`
		Payload payload `json:"payload"`
	}
	conditions := []any{}
	if wanted.Sources != nil || wanted.Spaces != nil {
		conditions = append(conditions, map[string]any{"should": []any{
			oneOf("source", wanted.Sources), oneOf("space", wanted.Spaces),
		}})
	}
	if wanted.Languages != nil {
		conditions = append(conditions, oneOf("language", wanted.Languages))
	}
	found, err := ask[struct {
		Points []match `json:"points"`
	}](ctx, i, http.MethodPost, place(in)+"/points/query", map[string]any{
		"query": wanted.Vector, "filter": map[string]any{"must": conditions}, "limit": wanted.Limit,
		"with_payload": true,
	})
	if err != nil {
		return nil, err
	}
	// Entries that are equally near come in the same order every time.
	slices.SortStableFunc(found.Points, func(one, other match) int {
		return cmp.Or(cmp.Compare(other.Score, one.Score), cmp.Compare(one.ID, other.ID))
	})
	entries := make([]knowledge.Entry, len(found.Points))
	for index, each := range found.Points {
		entries[index] = each.Payload.Entry(each.ID)
	}
	return entries, nil
}

// oneOf is the condition that a member of an entry has one of these values.
func oneOf[Value any](member string, values []Value) map[string]any {
	return map[string]any{"key": member, "match": map[string]any{"any": values}}
}
