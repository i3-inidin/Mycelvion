// The shelf behind the contract k09.ingest.v1, for tests with a running worker.

package connectortest

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/keeper"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/worker"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// bodyLimit is how large a delivery may be.
const bodyLimit = 64 << 20

// proof stands for an entry of the evidence chain.
var proof = wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)}

// The forms of k09.ingest.v1 as K09 reads them.
type (
	rights struct {
		Mode             string         `json:"mode"`
		Groups           []string       `json:"groups"`
		Persons          []string       `json:"persons"`
		Owner            string         `json:"owner"`
		OrganisationWide bool           `json:"organisation_wide"`
		TakenAt          wire.Timestamp `json:"taken_at"`
		Stale            bool           `json:"stale"`
	}
	metadata struct {
		Name           string         `json:"external_id"`
		Container      string         `json:"container"`
		MediaType      string         `json:"media_type"`
		Title          string         `json:"title"`
		Link           string         `json:"link"`
		Modified       wire.Timestamp `json:"modified"`
		Version        string         `json:"source_version"`
		Label          string         `json:"sensitivity_label"`
		Language       string         `json:"language"`
		ExternalAuthor *bool          `json:"external_author"`
		Rights         rights         `json:"rights"`
	}
	state struct {
		Token         string         `json:"delta_token,omitzero"`
		LastFullSync  wire.Timestamp `json:"last_full_sync,omitzero"`
		CompleteUntil wire.Timestamp `json:"complete_until,omitzero"`
		LeftOut       int            `json:"left_out"`
	}
)

// Serve lets the shelf answer k09.ingest.v1 until the test ends, and returns the settings that lead a worker
// to it.
func (s *Shelf) Serve(kernel *trusttest.Kernel) map[string]string {
	address := kernel.Serve("k09-ingest", server.Settings{
		Catalogue: worker.Catalogue, BodyLimit: bodyLimit,
		Provided: []server.Provided{{Contract: keeper.Contract, Handlers: server.Handlers{
			Own: s.own, ReadState: s.readState, SaveState: s.saveState, List: s.list,
			Deliver: s.deliver, Share: s.share, Delete: s.delete,
		}}},
	})
	return map[string]string{"K09_INGEST_ADDRESS": address}
}

// own and the functions below answer the operations of the contract.
func (s *Shelf) own(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	source, err := s.Own(ctx)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{
		"id": source.ID, "standard": source.Standard, "rights_mode": source.Mode, "live": false,
		"stopped": source.Stopped, "changed": wire.At(source.Changed),
	}), nil
}

func (s *Shelf) readState(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	reached, err := s.State(ctx, "")
	if err != nil {
		return nil, err
	}
	answer := state{Token: reached.Token, LeftOut: reached.LeftOut}
	if !reached.LastFullSync.IsZero() {
		answer.LastFullSync = wire.At(reached.LastFullSync)
	}
	if !reached.CompleteUntil.IsZero() {
		answer.CompleteUntil = wire.At(reached.CompleteUntil)
	}
	return server.JSON(http.StatusOK, answer), nil
}

func (s *Shelf) saveState(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var reached state
	if err := request.Decode(&reached); err != nil {
		return nil, err
	}
	return server.Empty(http.StatusNoContent), s.SaveState(ctx, "", syncs.State{
		Token: reached.Token, LastFullSync: reached.LastFullSync.Time, CompleteUntil: reached.CompleteUntil.Time,
		LeftOut: reached.LeftOut,
	})
}

func (s *Shelf) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	page, err := s.Items(ctx, "", wire.ID(request.Query.Get("after")))
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, len(page))
	for index, held := range page {
		items[index] = map[string]any{
			"object": held.Object, "external_id": held.Name, "source_version": held.Version,
		}
	}
	return server.JSON(http.StatusOK, map[string]any{"items": items}), nil
}

func (s *Shelf) deliver(ctx context.Context, request *server.Request) (*server.Answer, error) {
	parts, err := contract.Parts(request.Header.Get("Content-Type"), request.Body)
	if err != nil {
		return nil, err
	}
	var item metadata
	if err := json.Unmarshal(parts["metadata"].Content, &item); err != nil {
		return nil, err
	}
	err = s.Deliver(ctx, "", syncs.Delivery{
		Item: connector.Item{
			ID: item.Name, Version: item.Version, Container: item.Container, MediaType: item.MediaType,
			Title: item.Title, Link: item.Link, Modified: item.Modified.Time, Label: item.Label,
			Language: item.Language, ExternalAuthor: item.ExternalAuthor,
		},
		Readers: item.Rights.readers(), Content: parts["content"].Content,
		Key: wire.ID(request.Header.Get("Idempotency-Key")),
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, map[string]any{
		"object": s.Has()[item.Name].Object, "revision": 1, "rights_version": 1, "evidence": proof,
	}), nil
}

func (s *Shelf) share(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var named rights
	if err := request.Decode(&named); err != nil {
		return nil, err
	}
	version, err := s.Share(ctx, "", request.Path["external_id"], *named.readers())
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{"rights_version": 1, "source_version": version}), nil
}

func (s *Shelf) delete(ctx context.Context, request *server.Request) (*server.Answer, error) {
	name := request.Path["external_id"]
	object := s.Has()[name].Object
	if err := s.Delete(ctx, "", name); err != nil {
		return nil, err
	}
	return server.JSON(http.StatusAccepted, map[string]any{
		"object": object, "deletion_sequence": 1, "evidence": proof,
	}), nil
}

// readers returns the rights of an item as the shelf keeps them, or nil when an administrator maps them.
func (r rights) readers() *syncs.Readers {
	if r.Mode == "mapped" {
		return nil
	}
	return &syncs.Readers{
		Rights: connector.Rights{
			Groups: r.Groups, Persons: r.Persons, Owner: r.Owner, OrganisationWide: r.OrganisationWide,
		},
		Taken: r.TakenAt.Time, Stale: r.Stale,
	}
}
