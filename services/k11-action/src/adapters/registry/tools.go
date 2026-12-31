// Package registry asks K04 which tools are admitted in an area, and reads what their manifests say (K11 LLD
// 2.1 and 3.1; contracts k04.registry.v1 and k04.events.v1).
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
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/answers"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

const (
	purpose = "system.admissions"
	// kind is what K04 calls the entries of tools.
	kind = "tool"
	// timeout bounds one question. Every declaration that waits for the answer halts then.
	timeout = 2 * time.Second
	// longest is how long K11 uses an admission without asking again, whatever K04 says.
	longest = time.Minute
	// unchanging is how long K11 keeps a manifest. A manifest never changes, so this only saves memory.
	unchanging = 24 * time.Hour
	// maxKnown bounds each memory; with more tools and areas K04 is asked more often.
	maxKnown = 10_000

	subjectAdmissions = "mycelvion.k04.admissions"
	subjectEntries    = "mycelvion.k04.entries"
)

var (
	//go:embed generated/k04.registry.v1.json
	registryText []byte
	//go:embed generated/k04.events.v1.json
	eventsText []byte

	// Contract is the interface of K04.
	Contract = contract.MustLoad(registryText)
	// Events are what K04 tells the others.
	Events = contract.MustLoad(eventsText)
)

// Provider describes K04 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k04", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// place is a version of a tool in an area.
type place struct {
	tool    string
	version string
	area    wire.Area
}

// edition is a version of an entry of K04 with the hash of its manifest.
type edition struct {
	entry   wire.ID
	version string
	hash    wire.Hash
}

// Tools knows which tools K04 has admitted, from K04 or from its last answer. It implements
// declaration.Tools.
type Tools struct {
	calls      *client.Client
	catalogue  *problem.Catalogue
	admissions *answers.Kept[place, installation.Admission]
	manifests  *answers.Kept[edition, installation.Manifest]
}

// New returns the tools of K04. The client is one for Provider.
func New(calls *client.Client, catalogue *problem.Catalogue) *Tools {
	made := &Tools{calls: calls, catalogue: catalogue}
	made.admissions = answers.Keep(maxKnown, catalogue, made.ask)
	made.manifests = answers.Keep(maxKnown, catalogue, made.read)
	return made
}

// Admission implements declaration.Tools. A version that K04 does not know is not admitted.
func (t *Tools) Admission(
	ctx context.Context, tool, version string, area wire.Area,
) (installation.Admission, error) {
	return t.admissions.Of(ctx, place{tool, version, area})
}

// ask asks K04 about the admission in force, and gets the manifest of a version that is admitted.
func (t *Tools) ask(ctx context.Context, about place) (installation.Admission, time.Duration, error) {
	call, _ := callctx.From(ctx)
	call.Purpose = purpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var answer struct {
		Admitted bool      `json:"admitted"`
		Entry    wire.ID   `json:"entry"`
		Hash     wire.Hash `json:"manifest_hash"`
		Limits   struct {
			ActionTypes []string              `json:"action_types"`
			Autonomy    installation.Autonomy `json:"autonomy_ceiling"`
		} `json:"limits"`
		MaxAge int `json:"max_age"`
	}
	query := url.Values{
		"kind": {kind}, "subject": {about.tool}, "version": {about.version}, "area": {string(about.area)},
	}
	if _, err := t.calls.Call(ctx, "checkAdmission", client.Input{Query: query}, &answer); err != nil {
		return installation.Admission{}, 0, err
	}
	age := min(time.Duration(answer.MaxAge)*time.Second, longest)
	if !answer.Admitted {
		return installation.Admission{}, age, nil
	}
	if answer.Entry == "" || answer.Hash == "" {
		return installation.Admission{}, 0, t.unusable(fmt.Errorf("%s is admitted without its manifest", about.tool))
	}
	manifest, err := t.manifests.Of(ctx, edition{answer.Entry, about.version, answer.Hash})
	if err != nil {
		return installation.Admission{}, 0, err
	}
	return installation.Admission{
		Admitted: true, ActionTypes: answer.Limits.ActionTypes, Autonomy: answer.Limits.Autonomy, Manifest: manifest,
	}, age, nil
}

// read gets the manifest of a version and makes sure that it is the one K04 has admitted.
func (t *Tools) read(ctx context.Context, about edition) (installation.Manifest, time.Duration, error) {
	var found struct {
		Manifest jsontext.Value `json:"manifest"`
	}
	path := map[string]string{"entry": string(about.entry), "version": about.version}
	if _, err := t.calls.Call(ctx, "getVersion", client.Input{Path: path}, &found); err != nil {
		return installation.Manifest{}, 0, err
	}
	manifest, err := about.open(found.Manifest)
	if err != nil {
		return installation.Manifest{}, 0, t.unusable(err)
	}
	return manifest, unchanging, nil
}

// open reads the text of a manifest if it has the hash that K04 has admitted.
func (e edition) open(text []byte) (installation.Manifest, error) {
	canonical, err := wire.CanonicalJSON(text)
	if err != nil {
		return installation.Manifest{}, fmt.Errorf("manifest of %s: %w", e.entry, err)
	}
	if hash := wire.SHA256(canonical); hash != e.hash {
		return installation.Manifest{}, fmt.Errorf("manifest of %s with the hash %s, not %s", e.entry, hash, e.hash)
	}
	var manifest installation.Manifest
	if err := json.Unmarshal(canonical, &manifest); err != nil {
		return installation.Manifest{}, fmt.Errorf("manifest of %s: %w", e.entry, err)
	}
	return manifest, nil
}

// unusable reports an answer of K04 that K11 cannot work with.
func (t *Tools) unusable(cause error) error {
	return t.catalogue.New("internal.bad_response", problem.WithCause(fmt.Errorf("k04: %w", cause)))
}

// Watch lets the events of K04 end answers early. An event that gets lost only means that an answer is used
// until its time is over.
func (t *Tools) Watch(bus *events.Bus) error {
	for _, subject := range []string{subjectAdmissions, subjectEntries} {
		if err := bus.Watch(Events, subject, t.changed); err != nil {
			return err
		}
	}
	return nil
}

// changed forgets a tool in all areas, because an entry can belong to another area than its admissions.
func (t *Tools) changed(event events.Event) {
	var about struct {
		Kind    string `json:"kind"`
		Subject string `json:"subject"`
	}
	if err := event.Decode(&about); err != nil || about.Kind != kind {
		return
	}
	t.admissions.Forget(func(each place) bool { return each.tool == about.Subject })
}
