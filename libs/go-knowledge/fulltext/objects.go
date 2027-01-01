// What an index holds, whether the metadata know it or not.

package fulltext

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Objects returns the objects and statements of which the index holds something, also what no search finds: some at
// a time, after a place or from the beginning. The place of the next ones is empty at the end. That the partition
// has no index is no error.
func (i *Index) Objects(
	ctx context.Context, in knowledge.Partition, after wire.ID, limit int,
) (found []wire.ID, next wire.ID, err error) {
	object := map[string]any{"object": map[string]any{"terms": map[string]any{"field": "object"}}}
	each := map[string]any{"size": limit, "sources": []any{object}}
	if after != "" {
		each["after"] = map[string]any{"object": after}
	}
	body, err := json.Marshal(map[string]any{
		"size": 0, "aggs": map[string]any{"objects": map[string]any{"composite": each}},
	})
	if err != nil {
		return nil, "", i.program.Unusable(err)
	}
	answer, err := i.call(ctx, http.MethodPost, place(in)+"/_search?allow_partial_search_results=false", body,
		http.StatusOK, http.StatusNotFound)
	if err != nil || answer.Status == http.StatusNotFound {
		return nil, "", err
	}
	var held struct {
		TimedOut     bool `json:"timed_out"`
		Aggregations struct {
			Objects struct {
				Buckets []struct {
					Key struct {
						Object wire.ID `json:"object"`
					} `json:"key"`
				} `json:"buckets"`
			} `json:"objects"`
		} `json:"aggregations"`
	}
	if err := json.Unmarshal(answer.Body, &held); err != nil {
		return nil, "", i.program.Unusable(err)
	}
	if held.TimedOut {
		return nil, "", i.program.Failed(ctx, errors.New("the index has not counted to the end"))
	}
	for _, bucket := range held.Aggregations.Objects.Buckets {
		found = append(found, bucket.Key.Object)
	}
	if len(found) == limit {
		next = found[limit-1]
	}
	return found, next, nil
}
