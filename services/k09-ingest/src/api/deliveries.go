// Operations of k09.ingest.v1: what connectors deliver. The certificate of the caller says which
// connector it is; nobody is behind the call.

package api

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// page is how many items a page has when the caller does not say it.
const page = 1000

// Once carries out a request with an Idempotency-Key one time; a repeat gets the first answer.
type Once func(
	ctx context.Context, request *server.Request, work func(ctx context.Context) (*server.Answer, error),
) (*server.Answer, error)

// deliveries answers the calls of connectors.
type deliveries struct {
	service *ingest.Service
	once    Once
}

// held is a page of the items that K09 has.
type held struct {
	Items []knowledge.Held `json:"items"`
}

// deleted is the answer to a deletion.
type deleted struct {
	Object   wire.ID          `json:"object"`
	Sequence int64            `json:"deletion_sequence"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Deliveries returns the handlers of k09.ingest.v1.
func Deliveries(service *ingest.Service, once Once) server.Handlers {
	each := deliveries{service, once}
	return server.Handlers{
		"getOwnSource": each.getOwnSource, "listItems": each.listItems, "ingestItem": each.ingestItem,
		"deleteItem": each.deleteItem, "updateRights": each.updateRights,
		"getSyncState": each.getSyncState, "putSyncState": each.putSyncState,
	}
}

// getOwnSource says which source the caller delivers for.
func (d deliveries) getOwnSource(ctx context.Context, request *server.Request) (*server.Answer, error) {
	own, err := d.service.Own(ctx, request.Call.Caller)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, own), nil
}

// listItems lists what K09 has of a source.
func (d deliveries) listItems(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit := page
	if wanted := request.Query.Get("limit"); wanted != "" {
		number, err := strconv.Atoi(wanted)
		if err != nil {
			return nil, fmt.Errorf("limit of a page: %w", err)
		}
		limit = number
	}
	source, _ := addressed(request)
	items, err := d.service.Held(ctx, request.Call.Caller, source, wire.ID(request.Query.Get("after")), limit)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, held{items}), nil
}

// ingestItem takes in an item with its content.
func (d deliveries) ingestItem(ctx context.Context, request *server.Request) (*server.Answer, error) {
	parts, err := contract.Parts(request.Header.Get("Content-Type"), request.Body)
	if err != nil {
		return nil, err
	}
	metadata, content := parts["metadata"].Content, parts["content"].Content
	var item ingest.Item
	if err := json.Unmarshal(metadata, &item); err != nil {
		return nil, fmt.Errorf("metadata of an item: %w", err)
	}
	remembered, err := forComparison(request, metadata, content)
	if err != nil {
		return nil, err
	}
	var answer *server.Answer
	err = d.service.Take(ctx, request.Call.Caller, item, content,
		func(ctx context.Context, change func(ctx context.Context) (*ingest.Taken, error)) (err error) {
			answer, err = d.once(ctx, remembered, func(ctx context.Context) (*server.Answer, error) {
				taken, err := change(ctx)
				if err != nil {
					return nil, err
				}
				status := http.StatusOK
				if taken.New {
					status = http.StatusCreated
				}
				return server.JSON(status, taken), nil
			})
			return err
		})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// forComparison returns a delivery in the form in which it is compared with a repeat of it. A multipart
// body is not the same twice, because the boundary between its parts is new each time.
func forComparison(request *server.Request, metadata, content []byte) (*server.Request, error) {
	body, err := json.Marshal(struct {
		Metadata jsontext.Value `json:"metadata"`
		Content  wire.Hash      `json:"content"`
	}{metadata, wire.SHA256(content)})
	if err != nil {
		return nil, fmt.Errorf("metadata of an item: %w", err)
	}
	same := *request
	same.MediaType, same.Body = "application/json", body
	return &same, nil
}

// deleteItem deletes an item that is gone in its source.
func (d deliveries) deleteItem(ctx context.Context, request *server.Request) (*server.Answer, error) {
	source, name := addressed(request)
	deletion, err := d.service.Delete(ctx, request.Call.Caller, source, name)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusAccepted, deleted{deletion.Object, deletion.Sequence, deletion.Evidence}), nil
}

// updateRights keeps changed rights, or the notice that they have changed.
func (d deliveries) updateRights(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var named ingest.Rights
	if err := request.Decode(&named); err != nil {
		return nil, err
	}
	source, name := addressed(request)
	applied, err := d.service.ChangeRights(ctx, request.Call.Caller, source, name, named)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, applied), nil
}

// getSyncState returns what the connector reported last.
func (d deliveries) getSyncState(ctx context.Context, request *server.Request) (*server.Answer, error) {
	source, _ := addressed(request)
	sync, err := d.service.Progress(ctx, request.Call.Caller, source)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, sync), nil
}

// putSyncState keeps what the connector reports about its synchronisation.
func (d deliveries) putSyncState(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var report knowledge.Sync
	if err := request.Decode(&report); err != nil {
		return nil, err
	}
	source, _ := addressed(request)
	if err := d.service.Report(ctx, request.Call.Caller, source, report); err != nil {
		return nil, err
	}
	return server.Empty(http.StatusNoContent), nil
}

// addressed returns the source and the item that the path of a request names.
func addressed(request *server.Request) (source wire.ID, name string) {
	return wire.ID(request.Path["source"]), request.Path["external_id"]
}
