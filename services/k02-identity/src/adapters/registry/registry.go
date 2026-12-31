// Package registry asks K04 which agents it admits in an area, and with which limits (K02 LLD part 5, 4;
// contract k04.registry.v1).
package registry

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/answers"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

const (
	// purpose is that of every question, because the answer is the same whoever is behind the call.
	purpose = "system.admissions"
	// kind is what K04 calls the entries of agents.
	kind = "agent"
	// timeout bounds one question. The change that waits for the answer does not take place then.
	timeout = 2 * time.Second
	// longest is how long K02 uses an answer without asking again, whatever K04 says.
	longest = time.Minute
	// unchanging is how long K02 keeps what a manifest says. It never changes, so this only saves memory.
	unchanging = 24 * time.Hour
	// maxKnown bounds each memory; with more agents and areas K04 is asked more often.
	maxKnown = 10_000
)

//go:embed generated/k04.registry.v1.json
var contractText []byte

// Contract is the interface of K04.
var Contract = contract.MustLoad(contractText)

// Provider describes K04 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k04", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// place is an entry of K04 in an area.
type place struct {
	entry wire.ID
	area  wire.Area
}

// edition is a version of an entry with the hash of its manifest.
type edition struct {
	entry   wire.ID
	version string
	hash    wire.Hash
}

// manifest is what K02 needs to know from the manifest of an agent.
type manifest struct {
	Organisational bool `json:"organisational"`
}

// K04 implements agents.Admissions.
type K04 struct {
	calls      *client.Client
	catalogue  *problem.Catalogue
	admissions *answers.Kept[place, agents.Admission]
	manifests  *answers.Kept[edition, manifest]
}

// New returns the admissions of K04. The client is one for Provider.
func New(calls *client.Client, catalogue *problem.Catalogue) *K04 {
	made := &K04{calls: calls, catalogue: catalogue}
	made.admissions = answers.Keep(maxKnown, catalogue, made.ask)
	made.manifests = answers.Keep(maxKnown, catalogue, made.read)
	return made
}

// Of implements agents.Admissions. An entry that K04 does not know is not admitted.
func (k *K04) Of(ctx context.Context, entry wire.ID, area wire.Area) (agents.Admission, error) {
	return k.admissions.Of(ctx, place{entry, area})
}

// ask asks K04 about the version in force, and what its manifest says when it is admitted.
func (k *K04) ask(ctx context.Context, about place) (agents.Admission, time.Duration, error) {
	call, _ := callctx.From(ctx)
	call.Purpose = purpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var answer struct {
		Admitted bool      `json:"admitted"`
		Entry    wire.ID   `json:"entry"`
		Version  string    `json:"version"`
		Hash     wire.Hash `json:"manifest_hash"`
		Limits   struct {
			Ceiling    agents.Autonomy `json:"autonomy_ceiling"`
			MaxRuntime wire.Duration   `json:"max_runtime"`
		} `json:"limits"`
		MaxAge int `json:"max_age"`
	}
	query := url.Values{"kind": {kind}, "subject": {string(about.entry)}, "area": {string(about.area)}}
	if _, err := k.calls.Call(ctx, "checkAdmission", client.Input{Query: query}, &answer); err != nil {
		return agents.Admission{}, 0, err
	}
	if !answer.Admitted {
		// Somebody may be about to admit it, and nobody should have to wait for that afterwards.
		return agents.Admission{}, 0, nil
	}
	if answer.Entry != about.entry || answer.Version == "" || answer.Hash == "" {
		return agents.Admission{}, 0, k.unusable(fmt.Errorf("%s is admitted without its version", about.entry))
	}
	says, err := k.manifests.Of(ctx, edition{answer.Entry, answer.Version, answer.Hash})
	if err != nil {
		return agents.Admission{}, 0, err
	}
	return agents.Admission{
		Admitted: true, Ceiling: answer.Limits.Ceiling, MaxRuntime: answer.Limits.MaxRuntime,
		Organisational: says.Organisational,
	}, min(time.Duration(answer.MaxAge)*time.Second, longest), nil
}

// read gets the manifest of a version and makes sure that it is the one K04 has admitted.
func (k *K04) read(ctx context.Context, about edition) (manifest, time.Duration, error) {
	var found struct {
		Manifest jsontext.Value `json:"manifest"`
	}
	path := map[string]string{"entry": string(about.entry), "version": about.version}
	if _, err := k.calls.Call(ctx, "getVersion", client.Input{Path: path}, &found); err != nil {
		return manifest{}, 0, err
	}
	says, err := about.open(found.Manifest)
	if err != nil {
		return manifest{}, 0, k.unusable(err)
	}
	return says, unchanging, nil
}

// open reads the text of a manifest if it has the hash that K04 has admitted.
func (e edition) open(text []byte) (manifest, error) {
	canonical, err := wire.CanonicalJSON(text)
	if err != nil {
		return manifest{}, fmt.Errorf("manifest of %s: %w", e.entry, err)
	}
	if hash := wire.SHA256(canonical); hash != e.hash {
		return manifest{}, fmt.Errorf("manifest of %s with the hash %s, not %s", e.entry, hash, e.hash)
	}
	var says manifest
	if err := json.Unmarshal(canonical, &says); err != nil {
		return manifest{}, fmt.Errorf("manifest of %s: %w", e.entry, err)
	}
	return says, nil
}

// unusable reports an answer of K04 that K02 cannot work with.
func (k *K04) unusable(cause error) error {
	return k.catalogue.New("internal.bad_response", problem.WithCause(fmt.Errorf("k04: %w", cause)))
}
