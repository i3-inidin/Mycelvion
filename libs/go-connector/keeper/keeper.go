// Package keeper speaks to K09 for a connector worker (k09.ingest.v1). It makes every request once; when one
// is worth another attempt, the package syncs knows.
package keeper

import (
	"context"
	_ "embed" // for the contract
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// callTime bounds a request. An item can have many megabytes, and K09 answers when it is stored and
	// proven.
	callTime = time.Minute
	// page is how many items a page of what K09 has can hold.
	page = 1000
)

//go:embed generated/k09.ingest.v1.json
var contractText []byte

// Contract is k09.ingest.v1.
var Contract = contract.MustLoad(contractText)

// Keeper is the unit of K09 that takes what connectors deliver. It implements syncs.Keeper.
type Keeper struct{ calls *client.Client }

// The forms of k09.ingest.v1.
type (
	ownSource struct {
		ID       wire.ID        `json:"id"`
		Standard string         `json:"standard"`
		Mode     string         `json:"rights_mode"`
		Stopped  bool           `json:"stopped"`
		Changed  wire.Timestamp `json:"changed"`
	}
	syncState struct {
		Token         string         `json:"delta_token,omitzero"`
		LastFullSync  wire.Timestamp `json:"last_full_sync,omitzero"`
		CompleteUntil wire.Timestamp `json:"complete_until,omitzero"`
		LeftOut       int            `json:"left_out"`
	}
	heldItems struct {
		Items []struct {
			Object  wire.ID `json:"object"`
			Name    string  `json:"external_id"`
			Version string  `json:"source_version"`
		} `json:"items"`
	}
	rights struct {
		Mode             string         `json:"mode"`
		Groups           []string       `json:"groups,omitzero"`
		Persons          []string       `json:"persons,omitzero"`
		Owner            string         `json:"owner,omitzero"`
		OrganisationWide bool           `json:"organisation_wide,omitzero"`
		TakenAt          wire.Timestamp `json:"taken_at,omitzero"`
		Stale            bool           `json:"stale,omitzero"`
	}
	metadata struct {
		Source         wire.ID        `json:"source"`
		Name           string         `json:"external_id"`
		Container      string         `json:"container,omitzero"`
		MediaType      string         `json:"media_type"`
		Title          string         `json:"title,omitzero"`
		Link           string         `json:"link,omitzero"`
		Modified       wire.Timestamp `json:"modified"`
		Version        string         `json:"source_version,omitzero"`
		Label          string         `json:"sensitivity_label,omitzero"`
		Language       string         `json:"language,omitzero"`
		ExternalAuthor *bool          `json:"external_author,omitzero"`
		Rights         rights         `json:"rights"`
	}
)

// Provider names the unit for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k09-ingest", Address: address, Contract: Contract, Timeout: callTime}
}

// New returns K09 behind a client.
func New(calls *client.Client) *Keeper {
	return &Keeper{calls: calls}
}

// Own returns the source that names this worker as its connector.
func (k *Keeper) Own(ctx context.Context) (syncs.Source, error) {
	var own ownSource
	err := k.call(ctx, "getOwnSource", client.Input{}, &own)
	return syncs.Source{
		ID: own.ID, Standard: own.Standard, Mode: own.Mode, Stopped: own.Stopped, Changed: own.Changed.Time,
	}, err
}

// State returns how far K09 has the source.
func (k *Keeper) State(ctx context.Context, source wire.ID) (syncs.State, error) {
	var state syncState
	err := k.call(ctx, "getSyncState", client.Input{Path: of(source)}, &state)
	return syncs.State{
		Token: state.Token, LastFullSync: state.LastFullSync.Time, CompleteUntil: state.CompleteUntil.Time,
		LeftOut: state.LeftOut,
	}, err
}

// SaveState stores how far K09 has the source.
func (k *Keeper) SaveState(ctx context.Context, source wire.ID, state syncs.State) error {
	return k.call(ctx, "putSyncState", client.Input{Path: of(source), Body: syncState{
		state.Token, at(state.LastFullSync), at(state.CompleteUntil), state.LeftOut,
	}}, nil)
}

// Items returns a page of what K09 has of the source.
func (k *Keeper) Items(ctx context.Context, source, after wire.ID) ([]syncs.Held, error) {
	query := url.Values{"limit": {strconv.Itoa(page)}}
	if after != "" {
		query.Set("after", string(after))
	}
	var found heldItems
	if err := k.call(ctx, "listItems", client.Input{Path: of(source), Query: query}, &found); err != nil {
		return nil, err
	}
	items := make([]syncs.Held, len(found.Items))
	for index, each := range found.Items {
		items[index] = syncs.Held{Object: each.Object, Name: each.Name, Version: each.Version}
	}
	return items, nil
}

// Deliver gives K09 an item with its content.
func (k *Keeper) Deliver(ctx context.Context, source wire.ID, delivery syncs.Delivery) error {
	item := delivery.Item
	described, err := json.Marshal(metadata{
		Source: source, Name: item.ID, Container: item.Container, MediaType: item.MediaType, Title: item.Title,
		Link: item.Link, Modified: wire.At(item.Modified), Version: item.Version, Label: item.Label,
		Language: item.Language, ExternalAuthor: item.ExternalAuthor, Rights: form(delivery.Readers),
	})
	if err != nil {
		return fmt.Errorf("metadata of an item: %w", err)
	}
	mediaType, body, err := contract.Join(map[string]contract.Part{
		"metadata": {MediaType: "application/json", Content: described},
		"content":  {MediaType: "application/octet-stream", Content: delivery.Content},
	})
	if err != nil {
		return err
	}
	return k.call(ctx, "ingestItem", client.Input{
		Header: http.Header{"Idempotency-Key": {string(delivery.Key)}}, Raw: body, MediaType: mediaType,
	}, nil)
}

// Share replaces the readers of an item and returns the version of the content that K09 has.
func (k *Keeper) Share(
	ctx context.Context, source wire.ID, name string, readers syncs.Readers,
) (version string, err error) {
	var applied struct {
		Version string `json:"source_version"`
	}
	err = k.call(ctx, "updateRights", client.Input{Path: item(source, name), Body: form(&readers)}, &applied)
	return applied.Version, err
}

// Delete deletes an item that is gone in the source.
func (k *Keeper) Delete(ctx context.Context, source wire.ID, name string) error {
	return k.call(ctx, "deleteItem", client.Input{Path: item(source, name)}, nil)
}

// call makes a request. Its error is what K09 itself has said, or that it has not answered.
func (k *Keeper) call(ctx context.Context, operation string, input client.Input, into any) error {
	_, err := k.calls.Call(ctx, operation, input, into)
	if received, answered := client.Received(err); answered {
		return received
	}
	return err
}

// form returns the readers of an item as the contract has them. Without any an administrator maps them.
func form(readers *syncs.Readers) rights {
	switch {
	case readers == nil:
		return rights{Mode: "mapped"}
	case readers.Stale:
		return rights{Mode: "taken_over", TakenAt: at(readers.Taken), Stale: true}
	}
	return rights{
		Mode: "taken_over", Groups: readers.Groups, Persons: readers.Persons, Owner: readers.Owner,
		OrganisationWide: readers.OrganisationWide, TakenAt: at(readers.Taken),
	}
}

// at returns a time as the contract has it. No time stays none.
func at(moment time.Time) wire.Timestamp {
	if moment.IsZero() {
		return wire.Timestamp{}
	}
	return wire.At(moment)
}

// of and item are the paths of a source and of one of its items.
func of(source wire.ID) map[string]string {
	return map[string]string{"source": string(source)}
}

func item(source wire.ID, name string) map[string]string {
	return map[string]string{"source": string(source), "external_id": name}
}
