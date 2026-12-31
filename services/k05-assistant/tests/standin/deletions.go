// The deletion log of the stand-in for K09, and what it says about references.

package standin

import (
	"cmp"
	"context"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
)

// deletion is an entry of the deletion log.
type deletion struct {
	object wire.ID
	// statements are those that became invalid with the original.
	statements []wire.ID
}

// Delete adds originals to the deletion log. The first deletion has the number 1.
func (k *Knowledge) Delete(originals ...wire.ID) {
	for _, each := range originals {
		k.DeleteWith(each)
	}
}

// DeleteWith adds an original to the deletion log, with the statements that became invalid with it.
func (k *Knowledge) DeleteWith(original wire.ID, statements ...wire.ID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.gone = append(k.gone, deletion{original, statements})
}

// Restore gives K09 a database without any deletion, which knows nothing.
func (k *Knowledge) Restore() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.gone, k.blank = nil, true
}

// Reference is what K09 says about something that somebody has cited.
type Reference struct {
	ID    wire.ID `json:"id"`
	State string  `json:"state"`
}

// Stand says what has become of an original or a statement. Everything else is in force.
func (k *Knowledge) Stand(state string, id wire.ID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.states == nil {
		k.states = map[wire.ID]string{}
	}
	k.states[id] = state
}

// Blank says whether K09 knows nothing at all, as with an empty database.
func (k *Knowledge) Blank(blank bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.blank = blank
}

// Distort changes every answer about references from now on.
func (k *Knowledge) Distort(change func([]Reference) []Reference) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.distort = change
}

// checkReferences answers the operation of the same name.
func (k *Knowledge) checkReferences(_ context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		References []wire.ID `json:"references"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failure != "" {
		return nil, k.Errors.New(k.failure)
	}
	var found []Reference
	for _, id := range asked.References {
		state := cmp.Or(k.states[id], "in_force")
		if k.blank {
			state = "unknown"
		}
		found = append(found, Reference{id, state})
	}
	if k.distort != nil {
		found = k.distort(found)
	}
	return server.JSON(http.StatusOK, map[string]any{"references": found}), nil
}

// listDeletions answers the operation of the same name, two deletions at a time.
func (k *Knowledge) listDeletions(_ context.Context, request *server.Request) (*server.Answer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failure != "" {
		return nil, k.Errors.New(k.failure)
	}
	if request.Call.Purpose != knowledge.DeletionPurpose {
		return nil, k.Errors.New("forbidden.denied")
	}
	after, err := strconv.Atoi(request.Query.Get("after"))
	if err != nil {
		return nil, err
	}
	listed := []map[string]any{}
	for number := after + 1; number <= min(after+2, len(k.gone)); number++ {
		gone := map[string]any{
			"object": k.gone[number-1].object, "sequence": number, "reason": "source_deleted",
			"evidence": wire.EvidenceRef{Sequence: 3, Hash: wire.SHA256([]byte("deletion"))},
		}
		if statements := k.gone[number-1].statements; len(statements) > 0 {
			gone["statements"] = statements
		}
		listed = append(listed, gone)
	}
	return server.JSON(http.StatusOK, map[string]any{"deletions": listed, "watermark": len(k.gone)}), nil
}
