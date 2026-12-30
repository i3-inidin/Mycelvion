// The search by words.

package fulltext

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// fields are where the words are looked for. A word in the title says more than one in the text.
var fields = []string{
	"text", "text.german", "text.english", "text.identifier", "path",
	"title^2", "title.german^2", "title.english^2", "title.identifier^2",
}

// Question is what somebody looks for.
type Question struct {
	Words string
	// Sources and Languages narrow the search; nil means all.
	Sources   []wire.ID
	Languages []string
	// Limit is the largest number of entries that come back.
	Limit int
}

// Search returns the entries that fit best, the best first. An index that cannot search all of its
// entries is an error, never a shorter result.
func (i *Index) Search(ctx context.Context, in knowledge.Partition, wanted Question) ([]knowledge.Entry, error) {
	body, err := json.Marshal(wanted.request())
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
func (q Question) request() map[string]any {
	filter := []any{map[string]any{"term": map[string]any{"current": true}}}
	if q.Sources != nil {
		filter = append(filter, map[string]any{"terms": map[string]any{"source": q.Sources}})
	}
	if q.Languages != nil {
		filter = append(filter, map[string]any{"terms": map[string]any{"language": q.Languages}})
	}
	words := map[string]any{"query": q.Words, "type": "most_fields", "fields": fields}
	return map[string]any{
		"size": q.Limit, "track_total_hits": false,
		"query": map[string]any{"bool": map[string]any{
			"filter": filter, "must": map[string]any{"multi_match": words},
		}},
		"sort": []any{"_score", map[string]any{"object": "asc"}, map[string]any{"position": "asc"}},
	}
}
