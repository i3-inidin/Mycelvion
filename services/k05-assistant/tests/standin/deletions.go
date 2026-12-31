// The deletion log of the stand-in for K09.

package standin

import (
	"context"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
)

// Delete adds originals to the deletion log. The first deletion has the number 1.
func (k *Knowledge) Delete(originals ...wire.ID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.gone = append(k.gone, originals...)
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
		listed = append(listed, map[string]any{
			"object": k.gone[number-1], "sequence": number, "reason": "source_deleted",
			"evidence": wire.EvidenceRef{Sequence: 3, Hash: wire.SHA256([]byte("deletion"))},
		})
	}
	return server.JSON(http.StatusOK, map[string]any{"deletions": listed, "watermark": len(k.gone)}), nil
}
