// Package registry asks K04 about agents and about what they use, and registers new agents and versions (K08 LLD 2, 3
// and 5; contract k04.registry.v1).
package registry

import (
	"context"
	_ "embed"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

const (
	// timeout bounds one question, because a change of K08 waits for the answer.
	timeout = 5 * time.Second
	// page is the number of entries that K04 gives at once.
	page = 200
	// purpose is that of questions which K08 asks on its own account.
	purpose = "system.admissions"
	// curated is what a knowledge space says about itself into which only chosen people write (ADR-0037).
	curated = "curated"
)

//go:embed generated/k04.registry.v1.json
var contractText []byte

// Contract is the interface of K04.
var Contract = contract.MustLoad(contractText)

// Provider describes K04 for a client. Without it nobody knows who may do something, so that is a halt.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k04", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// K04 implements entries.Registry, drafts.Registry and runs.Registry.
type K04 struct {
	calls *client.Client
}

// New returns the registry of the installation. The client is one for Provider.
func New(calls *client.Client) *K04 {
	return &K04{calls: calls}
}

// Entry implements entries.Registry.
func (k *K04) Entry(ctx context.Context, id wire.ID) (*entries.Entry, error) {
	return one[entries.Entry](ctx, k.calls, "getEntry", map[string]string{"entry": string(id)})
}

// Version implements drafts.Registry and runs.Registry.
func (k *K04) Version(ctx context.Context, entry wire.ID, number string) (*drafts.Version, error) {
	path := map[string]string{"entry": string(entry), "version": number}
	return one[drafts.Version](ctx, k.calls, "getVersion", path)
}

// one returns what an operation answers, or nil when K04 does not know it or does not show it to the person.
func one[T any](
	ctx context.Context, calls *client.Client, operation string, path map[string]string,
) (*T, error) {
	var found T
	_, err := calls.Call(ctx, operation, client.Input{Path: path}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

// Agents implements entries.Registry.
func (k *K04) Agents(ctx context.Context) ([]wire.ID, error) {
	var agents []wire.ID
	query := url.Values{"kind": {"agent"}, "limit": {strconv.Itoa(page)}}
	for {
		var found []entries.Entry
		if _, err := k.calls.Call(ctx, "listEntries", client.Input{Query: query}, &found); err != nil {
			return nil, err
		}
		for _, entry := range found {
			agents = append(agents, entry.ID)
		}
		if len(found) < page {
			return agents, nil
		}
		query.Set("after", string(found[page-1].ID))
	}
}

// Register implements drafts.Registry. K04 keeps the answer to a key, so that a repeated request does not
// register the agent twice.
func (k *K04) Register(ctx context.Context, key string, wanted drafts.Agent) (entries.Entry, error) {
	body := map[string]any{
		"kind": "agent", "name": wanted.Name, "area": wanted.Area, "owner": wanted.Owner,
		"responsible": wanted.Responsible, "purpose": wanted.Purpose, "risk_class": wanted.Risk,
	}
	if wanted.CostRef != "" {
		body["cost_ref"] = wanted.CostRef
	}
	var made entries.Entry
	_, err := k.calls.Call(ctx, "registerEntry", client.Input{
		Header: http.Header{"Idempotency-Key": {key}}, Body: body,
	}, &made)
	return made, refused(err)
}

// Publish implements runs.Registry. K04 keeps the answer to a key here, too.
func (k *K04) Publish(ctx context.Context, key string, version runs.NewVersion) error {
	body := map[string]any{"version": version.Version, "manifest": version.Manifest, "test_run": version.Run}
	if version.Note != "" {
		body["change_note"] = version.Note
	}
	_, err := k.calls.Call(ctx, "registerVersion", client.Input{
		Path: map[string]string{"entry": string(version.Entry)}, Header: http.Header{"Idempotency-Key": {key}},
		Body: body,
	}, nil)
	return refused(err)
}

// same are the refusals of K04 that K08 has, too.
var same = []refusal.Reason{
	refusal.KeyReused, refusal.InvalidManifest, refusal.VersionExists, refusal.WrongState,
}

// refused turns a refusal of what the person wants into one of K08, in the words of K04. Every other error
// stays as it is.
func refused(err error) error {
	received, answered := client.Received(err)
	if !answered {
		return err
	}
	for _, reason := range same {
		if received.HasReason(string(reason)) {
			return refusal.New(reason, received.Detail)
		}
	}
	if received.Class == problem.Invalid && !received.HasReason("invalid.context") {
		return refusal.New(refusal.InvalidRequest, received.Detail)
	}
	return err
}

// Curated implements drafts.Registry. A space that is not admitted in the area is not curated, because
// nobody has looked at who writes into it.
func (k *K04) Curated(ctx context.Context, area wire.Area, spaces []string) ([]string, error) {
	ctx, cancel := forItself(ctx)
	defer cancel()
	var found []string
	for _, space := range spaces {
		version, err := k.admitted(ctx, area, "knowledge_space", space)
		if err != nil {
			return nil, err
		}
		if version != nil && version.Manifest.Writers == curated {
			found = append(found, space)
		}
	}
	return found, nil
}

// Tools implements drafts.Registry.
func (k *K04) Tools(ctx context.Context, area wire.Area, names []string) ([]tools.Tool, error) {
	ctx, cancel := forItself(ctx)
	defer cancel()
	found := make([]tools.Tool, 0, len(names))
	for _, name := range names {
		version, err := k.admitted(ctx, area, "tool", name)
		if err != nil {
			return nil, err
		}
		if version != nil {
			found = append(found, version.tool(name))
		}
	}
	return found, nil
}

// forItself returns a context for questions that K08 asks on its own account.
func forItself(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, purpose
	return callctx.With(ctx, call)
}

// version is an admitted version with what K08 needs of its manifest.
type version struct {
	Number   string    `json:"version"`
	Hash     wire.Hash `json:"manifest_hash"`
	Manifest struct {
		Writers     string            `json:"writers"`
		Description string            `json:"description"`
		Reads       []tools.Operation `json:"reads"`
		ActionTypes []string          `json:"action_types"`
	} `json:"manifest"`
	// allowed are the action types of the admission.
	allowed []string
}

// tool returns what an agent gets to know of a version of a tool. The admission can allow less than it offers.
func (v *version) tool(name string) tools.Tool {
	made := tools.Tool{Hash: v.Hash, Given: tools.Given{
		Tool: name + "@" + v.Number, Description: v.Manifest.Description, Reads: v.Manifest.Reads,
		ActionTypes: []string{},
	}}
	if made.Reads == nil {
		made.Reads = []tools.Operation{}
	}
	for _, action := range v.Manifest.ActionTypes {
		if slices.Contains(v.allowed, action) {
			made.ActionTypes = append(made.ActionTypes, action)
		}
	}
	return made
}

// admitted returns the version that is admitted in an area under a name, or nil.
func (k *K04) admitted(ctx context.Context, area wire.Area, kind, subject string) (*version, error) {
	var admission struct {
		Admitted bool    `json:"admitted"`
		Entry    wire.ID `json:"entry"`
		Version  string  `json:"version"`
		Limits   struct {
			ActionTypes []string `json:"action_types"`
		} `json:"limits"`
	}
	query := url.Values{"kind": {kind}, "subject": {subject}, "area": {string(area)}}
	_, err := k.calls.Call(ctx, "checkAdmission", client.Input{Query: query}, &admission)
	if err != nil || !admission.Admitted {
		return nil, err
	}
	path := map[string]string{"entry": string(admission.Entry), "version": admission.Version}
	found := version{allowed: admission.Limits.ActionTypes}
	if _, err = k.calls.Call(ctx, "getVersion", client.Input{Path: path}, &found); err != nil {
		return nil, err
	}
	return &found, nil
}
