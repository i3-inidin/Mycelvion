// Package fulltext finds passages by their words, with an index in OpenSearch for each generation of each
// area (K09 LLD 1 and 7). It holds the text of the passages, because no search works without it. It is
// trusted for finding and never for deciding: what somebody may see, the metadata say.
package fulltext

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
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

// definition is how an index reads the texts: as German, as English, and with identifiers in one piece.
//
//go:embed index.json
var definition []byte

// Index is the full-text index of all areas.
type Index struct {
	program *program.Program

	mu sync.Mutex
	// known are the partitions whose index is there.
	known map[knowledge.Partition]bool
}

// Open returns the index that the settings of a unit name. While it does not work, the health of the unit
// says why.
func Open(base *unit.Base) *Index {
	made := &Index{program: program.Open(base, "k09-search"), known: map[knowledge.Partition]bool{}}
	made.program.Watch(base, made.look)
	return made
}

// look checks whether the index works.
func (i *Index) look(ctx context.Context) error {
	_, err := i.call(ctx, http.MethodGet, "/", nil, http.StatusOK)
	return err
}

// Put adds entries, or replaces those of the same passages. Once it returns, every search finds them.
func (i *Index) Put(ctx context.Context, in knowledge.Partition, entries []knowledge.Entry) error {
	if err := i.prepare(ctx, in); err != nil {
		return err
	}
	changes := make([]change, len(entries))
	for index, entry := range entries {
		changes[index] = change{"index", entry.Passage.ID, kept{document.Of(entry), true}}
	}
	err := i.apply(ctx, in, changes)
	if err != nil {
		i.note(in, false)
	}
	return err
}

// Retire hides passages from every search. Whoever knows the ID of one still gets it.
func (i *Index) Retire(ctx context.Context, in knowledge.Partition, passages []wire.ID) error {
	changes := make([]change, len(passages))
	for index, id := range passages {
		changes[index] = change{"update", id, map[string]any{"doc": map[string]any{"current": false}}}
	}
	return i.apply(ctx, in, changes)
}

// Remove deletes everything the index holds of an object, also what the metadata do not know. That the
// partition has no index is no error.
func (i *Index) Remove(ctx context.Context, from knowledge.Partition, object wire.ID) error {
	body, err := json.Marshal(map[string]any{"query": map[string]any{"term": map[string]any{"object": object}}})
	if err != nil {
		return i.program.Unusable(err)
	}
	answer, err := i.call(ctx, http.MethodPost, place(from)+"/_delete_by_query?refresh=true", body,
		http.StatusOK, http.StatusNotFound)
	if err != nil || answer.Status == http.StatusNotFound {
		return err
	}
	var done struct {
		TimedOut bool  `json:"timed_out"`
		Failures []any `json:"failures"`
	}
	if err := json.Unmarshal(answer.Body, &done); err != nil {
		return i.program.Unusable(err)
	}
	if done.TimedOut || len(done.Failures) > 0 {
		return i.program.Failed(ctx, fmt.Errorf("%d entries of an object are left", len(done.Failures)))
	}
	return nil
}

// Get returns the entry of a passage, also when no search finds it any more, or nil.
func (i *Index) Get(ctx context.Context, in knowledge.Partition, passage wire.ID) (*knowledge.Entry, error) {
	answer, err := i.call(ctx, http.MethodGet, place(in)+"/_doc/"+string(passage), nil,
		http.StatusOK, http.StatusNotFound)
	if err != nil || answer.Status == http.StatusNotFound {
		return nil, err
	}
	var found hit
	if err := json.Unmarshal(answer.Body, &found); err != nil {
		return nil, i.program.Unusable(err)
	}
	entry := found.entry()
	return &entry, nil
}

// Entries returns the entries of passages, also of those that no search finds any more. What the index does
// not have is missing.
func (i *Index) Entries(
	ctx context.Context, in knowledge.Partition, passages []wire.ID,
) (map[wire.ID]knowledge.Entry, error) {
	body, err := json.Marshal(map[string]any{"ids": passages})
	if err != nil {
		return nil, i.program.Unusable(err)
	}
	answer, err := i.call(ctx, http.MethodPost, place(in)+"/_mget", body, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var found struct {
		Documents []struct {
			hit
			Found bool `json:"found"`
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(answer.Body, &found); err != nil {
		return nil, i.program.Unusable(err)
	}
	entries := map[wire.ID]knowledge.Entry{}
	for _, each := range found.Documents {
		if each.Error.Type != "" {
			return nil, i.program.Failed(ctx, errors.New(each.Error.Type))
		}
		if each.Found {
			entries[each.ID] = each.entry()
		}
	}
	return entries, nil
}

// prepare creates the index of a partition when it is not there yet. One that an earlier version of the unit
// has created learns the members of an entry that this version has added.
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
	if there {
		err = i.extend(ctx, in)
	} else {
		err = i.create(ctx, in)
	}
	i.note(in, err == nil)
	return err
}

// create creates the index of a partition.
func (i *Index) create(ctx context.Context, in knowledge.Partition) error {
	_, err := i.call(ctx, http.MethodPut, place(in), definition, http.StatusOK)
	if err == nil {
		return nil
	}
	// Somebody else may have been faster.
	there, last := i.exists(ctx, in)
	if last != nil || !there {
		return errors.Join(err, last)
	}
	return nil
}

// extend tells an index which members an entry has now.
func (i *Index) extend(ctx context.Context, in knowledge.Partition) error {
	var form struct {
		Members jsontext.Value `json:"mappings"`
	}
	if err := json.Unmarshal(definition, &form); err != nil {
		return i.program.Unusable(err)
	}
	_, err := i.call(ctx, http.MethodPut, place(in)+"/_mapping", form.Members, http.StatusOK)
	return err
}

// exists reports whether a partition has an index.
func (i *Index) exists(ctx context.Context, in knowledge.Partition) (bool, error) {
	answer, err := i.call(ctx, http.MethodHead, place(in), nil, http.StatusOK, http.StatusNotFound)
	if err != nil {
		return false, err
	}
	return answer.Status == http.StatusOK, nil
}

// note notes whether the index of a partition is there.
func (i *Index) note(in knowledge.Partition, there bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.known[in] = there
}

// call sends a request and returns an answer with one of the expected statuses.
func (i *Index) call(ctx context.Context, method, path string, body []byte, expected ...int) (*program.Answer, error) {
	answer, err := i.program.Call(ctx, program.Request{
		Method: method, Path: path, Body: body, Time: timeout,
		Header: map[string]string{"Content-Type": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	if !slices.Contains(expected, answer.Status) {
		return nil, i.program.Refused(ctx, answer.Status, reason(answer.Body))
	}
	return answer, nil
}

// reason returns the kind of an error. Its text can have content in it, so nobody gets to see that.
func reason(body []byte) string {
	var answer struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.Error.Type == "" {
		return "without a reason"
	}
	return fmt.Sprintf("%.100q", answer.Error.Type)
}

// place returns the path of the index of a partition. The name of an area has no dot, so no partition has
// a name that begins like that of another.
func place(in knowledge.Partition) string {
	return fmt.Sprintf("/k09.%s.%d", in.Area, in.Generation)
}
