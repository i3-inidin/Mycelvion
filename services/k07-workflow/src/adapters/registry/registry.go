// Package registry keeps the definitions of workflows in K04 and asks there which ones are admitted (K07 LLD
// 2.1; contract k04.registry.v1).
package registry

import (
	"context"
	_ "embed"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/library"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

const (
	// timeout bounds one question, because a person waits for the answer.
	timeout = 5 * time.Second
	// page is the number of entries that K04 gives at once.
	page = 200
	// purpose is that of questions which K07 asks on its own account.
	purpose = "system.admissions"
	// kind is what a definition is in K04.
	kind = "workflow"
	// active is the state of an entry that nobody has retired.
	active = "active"
)

//go:embed generated/k04.registry.v1.json
var contractText []byte

// Contract is the interface of K04.
var Contract = contract.MustLoad(contractText)

// Provider describes K04 for a client. Without it nobody knows what is admitted, so that is a halt.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k04", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// K04 implements library.Registry.
type K04 struct {
	calls *client.Client
}

// New returns the registry of the installation. The client is one for Provider.
func New(calls *client.Client) *K04 {
	return &K04{calls: calls}
}

// Find implements library.Registry.
func (k *K04) Find(ctx context.Context, area wire.Area, name string) (*library.Entry, error) {
	found, err := k.list(ctx, url.Values{"area": {string(area)}, "subject": {name}})
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// Entries implements library.Registry.
func (k *K04) Entries(ctx context.Context, area wire.Area) ([]library.Entry, error) {
	ctx, cancel := alone(ctx)
	defer cancel()
	return k.list(ctx, url.Values{"area": {string(area)}})
}

// list returns the active workflows that a query finds, from all pages.
func (k *K04) list(ctx context.Context, query url.Values) ([]library.Entry, error) {
	query.Set("kind", kind)
	query.Set("limit", strconv.Itoa(page))
	var all []library.Entry
	for {
		var found []struct {
			library.Entry

			State string `json:"state"`
		}
		if _, err := k.calls.Call(ctx, "listEntries", client.Input{Query: query}, &found); err != nil {
			return nil, err
		}
		for _, each := range found {
			if each.State == active {
				all = append(all, each.Entry)
			}
		}
		if len(found) < page {
			return all, nil
		}
		query.Set("after", string(found[page-1].ID))
	}
}

// Register implements library.Registry. K04 keeps the answer to a key.
func (k *K04) Register(ctx context.Context, key string, wanted library.NewEntry) (library.Entry, error) {
	var made library.Entry
	_, err := k.calls.Call(ctx, "registerEntry", client.Input{Header: once(key), Body: map[string]any{
		"kind": kind, "name": wanted.Name, "subject": wanted.Name, "area": wanted.Area, "owner": wanted.Owner,
		"responsible": wanted.Owner, "purpose": wanted.Purpose, "risk_class": wanted.Risk,
	}}, &made)
	return made, refused(err)
}

// Publish implements library.Registry.
func (k *K04) Publish(ctx context.Context, key string, entry wire.ID, made *definition.Definition) error {
	_, err := k.calls.Call(ctx, "registerVersion", client.Input{
		Path: map[string]string{"entry": string(entry)}, Header: once(key),
		Body: map[string]any{"version": made.Version, "manifest": made.Manifest},
	}, nil)
	return refused(err)
}

// Propose implements library.Registry. A workflow has no limits; its admission is all or nothing (K04 LLD 3).
func (k *K04) Propose(ctx context.Context, key string, entry wire.ID, version string, area wire.Area) error {
	_, err := k.calls.Call(ctx, "requestAdmission", client.Input{Header: once(key), Body: map[string]any{
		"entry": entry, "version": version, "area": area, "limits": map[string]any{},
	}}, nil)
	return refused(err)
}

// Admission implements library.Registry.
func (k *K04) Admission(ctx context.Context, area wire.Area, name, version string) (library.Admission, error) {
	ctx, cancel := alone(ctx)
	defer cancel()
	query := url.Values{"kind": {kind}, "subject": {name}, "area": {string(area)}}
	if version != "" {
		query.Set("version", version)
	}
	var admission library.Admission
	_, err := k.calls.Call(ctx, "checkAdmission", client.Input{Query: query}, &admission)
	return admission, err
}

// Manifest implements library.Registry.
func (k *K04) Manifest(ctx context.Context, entry wire.ID, version string) (library.Manifest, error) {
	ctx, cancel := alone(ctx)
	defer cancel()
	var kept library.Manifest
	path := map[string]string{"entry": string(entry), "version": version}
	_, err := k.calls.Call(ctx, "getVersion", client.Input{Path: path}, &kept)
	return kept, err
}

// alone returns the context of a question that K07 asks on its own account: the answer is the same whoever is
// behind the call.
func alone(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, purpose
	return callctx.With(ctx, call)
}

// once returns the header with the key of a change.
func once(key string) http.Header {
	return http.Header{"Idempotency-Key": {key}}
}

// refused turns what K04 says about the wish of a person into the words of K07. Every other error stays as it
// is, also that K03 does not let the person do it.
func refused(err error) error {
	received, answered := client.Received(err)
	switch {
	case !answered:
		return err
	case received.HasReason("conflict.version_exists"):
		return library.ErrExists
	case received.HasReason("conflict.idempotency"):
		return refusal.New(refusal.KeyReused, received.Detail)
	case received.HasReason("invalid.manifest"), received.HasReason("invalid.purpose"):
		return refusal.New(refusal.InvalidDefinition, "K04: "+received.Detail)
	case received.Class == problem.Conflict:
		return refusal.New(refusal.NotRegistered, "K04: "+received.Detail)
	case received.Class == problem.Invalid && !received.HasReason("invalid.context"):
		return refusal.New(refusal.InvalidRequest, "K04: "+received.Detail)
	}
	return err
}
