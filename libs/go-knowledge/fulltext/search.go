// The search by words.

package fulltext

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
)

// fields are where the words are looked for. A word in the title says more than one in the text.
var fields = []string{
	"text", "text.german", "text.english", "text.identifier", "path",
	"title^2", "title.german^2", "title.english^2", "title.identifier^2",
}

// Search returns the entries that fit best, the best first. An index that cannot search all of its
// entries is an error, never a shorter result.
func (i *Index) Search(
	ctx context.Context, in knowledge.Partition, wanted knowledge.Question,
) ([]knowledge.Entry, error) {
	body, err := json.Marshal(request(wanted))
	if err != nil {
		return nil, i.program.Unusable(err)
	}
	answer, err := i.call(ctx, http.MethodPost, place(in)+"/_search?allow_partial_search_results=false", body,
		http.StatusOK)
	if err != nil {
		return nil, err
	}
	var found struct {
		TimedOut bool `json:"timed_out"`
		Hits     struct {
			Hits []hit `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(answer.Body, &found); err != nil {
		return nil, i.program.Unusable(err)
	}
	if found.TimedOut {
		return nil, i.program.Failed(ctx, errors.New("the search has not ended"))
	}
	entries := make([]knowledge.Entry, len(found.Hits.Hits))
	for index, each := range found.Hits.Hits {
		entries[index] = each.entry()
	}
	return entries, nil
}

// request returns the request for a question. How many entries there are is not asked for, because
// nobody may learn it.
func request(wanted knowledge.Question) map[string]any {
	filter := []any{map[string]any{"term": map[string]any{"current": true}}}
	if wanted.Sources != nil || wanted.Spaces != nil {
		filter = append(filter, map[string]any{"bool": map[string]any{"minimum_should_match": 1, "should": []any{
			map[string]any{"terms": map[string]any{"source": wanted.Sources}},
			map[string]any{"terms": map[string]any{"space": wanted.Spaces}},
		}}})
	}
	if wanted.Languages != nil {
		filter = append(filter, map[string]any{"terms": map[string]any{"language": wanted.Languages}})
	}
	words := map[string]any{"query": wanted.Words, "type": "most_fields", "fields": fields}
	return map[string]any{
		"size": wanted.Limit, "track_total_hits": false,
		"query": map[string]any{"bool": map[string]any{
			"filter": filter, "must": map[string]any{"multi_match": words},
		}},
		"sort": []any{"_score", map[string]any{"object": "asc"}, map[string]any{"position": "asc"}},
	}
}
