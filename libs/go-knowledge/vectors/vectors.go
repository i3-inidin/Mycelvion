// Package vectors finds passages by what they mean, with a collection in Qdrant for each generation of each
// area (K09 LLD 1 and 7). All vectors of a generation come from one model. With each of them the collection
// has the whole entry, so that a question can be answered while the full-text index is away. Like that one,
// it is trusted for finding and never for deciding.
package vectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/document"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/program"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// timeout bounds one request to the index.
const timeout = 30 * time.Second

// searched are the members of an entry by which searches and deletions choose.
var searched = []string{"source", "space", "object", "language"}

// Index is the index of the vectors of all areas.
type Index struct {
	program *program.Program

	mu sync.Mutex
	// known are the partitions whose collection is there.
	known map[knowledge.Partition]bool
}

// payload is an entry as the index keeps it beside its vector.
type payload struct {
	document.Document
	// Described is the hash of title and link. A vector is out of date when they have changed.
	Described wire.Hash `json:"described"`
}

// point is a passage in the index.
type point struct {
	ID      wire.ID   `json:"id"`
	Vector  []float32 `json:"vector"`
	Payload payload   `json:"payload"`
}

// Open returns the index that the settings of a unit name. While it does not work, the health of the unit
// says why.
func Open(base *unit.Base) *Index {
	made := &Index{program: program.Open(base, "k09-vectors"), known: map[knowledge.Partition]bool{}}
	made.program.Watch(base, func(ctx context.Context) error {
		_, err := made.call(ctx, http.MethodGet, "/readyz", nil)
		return err
	})
	return made
}

// Put adds entries with their vectors, or replaces those of the same passages. Once it returns, every
// search finds them.
func (i *Index) Put(
	ctx context.Context, in knowledge.Partition, entries []knowledge.Entry, vectors [][]float32,
) error {
	if len(entries) != len(vectors) {
		return i.program.Unusable(fmt.Errorf("%d vectors for %d passages", len(vectors), len(entries)))
	}
	points := make([]point, len(entries))
	for index, entry := range entries {
		described, err := entry.Described.Hash()
		if err != nil {
			return i.program.Unusable(err)
		}
		points[index] = point{entry.Passage.ID, vectors[index], payload{document.Of(entry), described}}
	}
	if err := i.prepare(ctx, in); err != nil {
		return err
	}
	err := i.change(ctx, http.MethodPut, place(in)+"/points", map[string]any{"points": points})
	if err != nil {
		i.note(in, false)
	}
	return err
}

// Known returns those of the passages that have a vector made with this title and link.
func (i *Index) Known(
	ctx context.Context, in knowledge.Partition, passages []wire.ID, described wire.Hash,
) (map[wire.ID]bool, error) {
	if err := i.prepare(ctx, in); err != nil {
		return nil, err
	}
	found, err := ask[struct {
		Points []struct {
			ID wire.ID `json:"id"`
		} `json:"points"`
	}](ctx, i, http.MethodPost, place(in)+"/points/scroll", map[string]any{
		"filter": map[string]any{"must": []any{
			map[string]any{"has_id": passages}, equals("described", string(described)),
		}},
		"limit": max(1, len(passages)), "with_payload": false, "with_vector": false,
	})
	known := map[wire.ID]bool{}
	for _, each := range found.Points {
		known[each.ID] = true
	}
	return known, err
}

// Keep deletes every vector of an object but those of these passages, also what the metadata do not know.
// That the partition has no collection is no error.
func (i *Index) Keep(ctx context.Context, in knowledge.Partition, object wire.ID, passages []wire.ID) error {
	there, err := i.exists(ctx, in)
	if err != nil || !there {
		return err
	}
	others := map[string]any{"must": []any{equals("object", string(object))}}
	if len(passages) > 0 {
		others["must_not"] = []any{map[string]any{"has_id": passages}}
	}
	return i.change(ctx, http.MethodPost, place(in)+"/points/delete", map[string]any{"filter": others})
}

// prepare creates the collection of a partition when it is not there yet. Each step can be repeated.
func (i *Index) prepare(ctx context.Context, in knowledge.Partition) error {
	i.mu.Lock()
	known := i.known[in]
	i.mu.Unlock()
	if known {
		return nil
	}
	there, err := i.exists(ctx, in)
	if err != nil {
		return err
	}
	if !there {
		form := map[string]any{"vectors": map[string]any{"size": in.Dimensions, "distance": "Cosine"}}
		if _, err := i.call(ctx, http.MethodPut, place(in), form); err != nil {
			// Somebody else may have been faster.
			if there, last := i.exists(ctx, in); last != nil || !there {
				return errors.Join(err, last)
			}
		}
	}
	for _, name := range searched {
		field := map[string]any{"field_name": name, "field_schema": "keyword"}
		if err := i.change(ctx, http.MethodPut, place(in)+"/index", field); err != nil {
			return err
		}
	}
	i.note(in, true)
	return nil
}

// exists reports whether a partition has a collection.
func (i *Index) exists(ctx context.Context, in knowledge.Partition) (bool, error) {
	found, err := ask[struct {
		Exists bool `json:"exists"`
	}](ctx, i, http.MethodGet, place(in)+"/exists", nil)
	return found.Exists, err
}

// note notes whether the collection of a partition is there.
func (i *Index) note(in knowledge.Partition, there bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.known[in] = there
}

// change sends a change and returns once every search sees it.
func (i *Index) change(ctx context.Context, method, path string, body any) error {
	done, err := ask[struct {
		Status string `json:"status"`
	}](ctx, i, method, path+"?wait=true", body)
	if err == nil && done.Status != "completed" {
		return i.program.Failed(ctx, fmt.Errorf("a change is %.40q", done.Status))
	}
	return err
}

// ask sends a request and returns the result in its answer.
func ask[Result any](ctx context.Context, i *Index, method, path string, body any) (Result, error) {
	var answer struct {
		Result Result `json:"result"`
	}
	text, err := i.call(ctx, method, path, body)
	if err != nil {
		return answer.Result, err
	}
	if err := json.Unmarshal(text, &answer); err != nil {
		return answer.Result, i.program.Unusable(err)
	}
	return answer.Result, nil
}

// call sends a request and returns the text of the answer. The text of an error can have content in it, so
// nobody gets to see that.
func (i *Index) call(ctx context.Context, method, path string, body any) ([]byte, error) {
	wanted := program.Request{Method: method, Path: path, Time: timeout}
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return nil, i.program.Unusable(err)
		}
		wanted.Body, wanted.Header = text, map[string]string{"Content-Type": "application/json"}
	}
	answer, err := i.program.Call(ctx, wanted)
	if err != nil {
		return nil, err
	}
	if answer.Status != http.StatusOK {
		return nil, i.program.Refused(ctx, answer.Status, "no reason is shown")
	}
	return answer.Body, nil
}

// equals is the condition that a member of an entry has a value.
func equals(member, value string) map[string]any {
	return map[string]any{"key": member, "match": map[string]any{"value": value}}
}

// place returns the path of the collection of a partition. The name of an area has no dot, so no partition
// has a name that begins like that of another.
func place(in knowledge.Partition) string {
	return fmt.Sprintf("/collections/k09.%s.%d", in.Area, in.Generation)
}
