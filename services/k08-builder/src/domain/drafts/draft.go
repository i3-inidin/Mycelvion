// Package drafts has the rules of drafts: how one begins, who sees and changes it, and what its test set
// still lacks (K08 LLD 2 and 3). It reads and writes nothing itself; Registry, Records and Book do that.
package drafts

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// Summary is a draft without its content (DraftSummary in the contract).
type Summary struct {
	ID       wire.ID   `json:"id"`
	Entry    wire.ID   `json:"entry"`
	Area     wire.Area `json:"area"`
	Template string    `json:"template,omitzero"`
	Revision int       `json:"revision"`
	// StateHash is that of definition and test set together: what a test run has tested.
	StateHash wire.Hash      `json:"state_hash"`
	Created   wire.Timestamp `json:"created"`
	Updated   wire.Timestamp `json:"updated"`
	Published string         `json:"published,omitzero"`
}

// Draft is a definition with its test set on the way to a version (Draft in the contract).
type Draft struct {
	Summary
	// Manifest is canonical JSON (RFC 8785), so that K04 computes the same hash.
	Manifest     jsontext.Value `json:"manifest"`
	ManifestHash wire.Hash      `json:"manifest_hash"`
	Suite        suites.Suite   `json:"-"`
}

// Shown is a draft with what is still wrong with its definition.
type Shown struct {
	Draft
	Problems []string `json:"problems"`
}

// shown returns the draft as people see it.
func (d Draft) shown() Shown {
	return Shown{Draft: d, Problems: definition.Problems(d.Manifest)}
}

// newDraft returns a draft of an entry without content.
func newDraft(entry entries.Entry, template string) Draft {
	now := wire.Now()
	return Draft{Summary: Summary{
		ID: wire.NewID(), Entry: entry.ID, Area: entry.Area, Template: template, Created: now, Updated: now,
	}}
}

// with returns the draft with another content and the next revision. The same content is no change.
func (d Draft) with(manifest jsontext.Value, suite suites.Suite) (Draft, error) {
	canonical, err := wire.CanonicalJSON(manifest)
	if err != nil {
		return Draft{}, refusal.New(refusal.InvalidManifest, "it has no canonical form (RFC 8785): "+err.Error())
	}
	state, err := wire.Canonical(struct {
		Manifest jsontext.Value `json:"manifest"`
		Suite    suites.Suite   `json:"suite"`
	}{canonical, suite})
	if err != nil {
		return Draft{}, fmt.Errorf("state of draft %s: %w", d.ID, err)
	}
	if hash := wire.SHA256(state); hash != d.StateHash {
		d.StateHash = hash
		d.Revision++
		d.Updated = wire.Now()
	}
	d.Manifest, d.ManifestHash, d.Suite = canonical, wire.SHA256(canonical), suite
	return d, nil
}

// New is what somebody wants to begin (DraftNew in the contract): a new agent, or another version of one.
type New struct {
	Agent *Agent  `json:"agent"`
	Entry wire.ID `json:"entry"`
	// Version is one of the entry to begin with, together with its tests.
	Version  string `json:"version"`
	Template string `json:"template"`
	// Names are those that the needs of the template have in K04.
	Names map[string]string `json:"names"`
}

// Agent is what K04 has to know about a new agent before anything else (AgentNew in the contract).
type Agent struct {
	Name        string         `json:"name"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Purpose     string         `json:"purpose"`
	Risk        string         `json:"risk_class"`
	CostRef     string         `json:"cost_ref"`
	// Area is that of the person who begins it.
	Area wire.Area `json:"-"`
}

// Tested is what a test run of a version has tested.
type Tested struct {
	Template string
	Suite    suites.Suite
}

// Version is what K04 says about a version of an agent.
type Version struct {
	Manifest jsontext.Value `json:"manifest"`
	Hash     wire.Hash      `json:"manifest_hash"`
	Origin   string         `json:"origin"`
	TestRun  wire.ID        `json:"test_run"`
}
