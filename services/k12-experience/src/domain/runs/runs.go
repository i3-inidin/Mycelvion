// Package runs has the rules of run records: what a component may say about a run, and what of it counts
// (K12 LLD 2.1 and 3.1).
package runs

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrOrigin is returned for a part with an origin that its sender cannot produce.
var ErrOrigin = errors.New("the sender cannot produce this origin")

// Origin says where a part of a run comes from. Everything but content that was read is a signal to
// learn from (I-10).
type Origin string

// The origins of the contract.
const (
	AgentAction    Origin = "agent_action"
	ToolResponse   Origin = "tool_response"
	UserFeedback   Origin = "user_feedback"
	Reconciliation Origin = "target_reconciliation"
	ContentRead    Origin = "content_read"
)

// outcome is the kind of a part that says how the run ended for its sender.
const outcome = "outcome"

// origins says who can send which origin. What a person says comes only as feedback.
var origins = map[string][]Origin{
	"k05": {AgentAction, ContentRead},
	"k06": {AgentAction, ContentRead},
	"k09": {ToolResponse, ContentRead},
	"k10": {ToolResponse},
	"k11": {ToolResponse, Reconciliation},
}

// Part is one thing that happened in a run, in the form of the contract.
type Part struct {
	Origin   Origin            `json:"origin"`
	Kind     string            `json:"kind"`
	Code     string            `json:"code,omitzero"`
	Ref      string            `json:"ref,omitzero"`
	Object   wire.ID           `json:"object,omitzero"`
	Source   string            `json:"source,omitzero"`
	Evidence *wire.EvidenceRef `json:"evidence,omitzero"`
}

// Record is what a component saw of a run, in the form of the contract.
type Record struct {
	Run          wire.ID           `json:"run"`
	Task         string            `json:"task"`
	Route        string            `json:"route,omitzero"`
	ToolVersions map[string]string `json:"tool_versions,omitzero"`
	Parts        []Part            `json:"parts"`
	EntriesUsed  []wire.ID         `json:"entries_used,omitzero"`
}

// Check returns ErrOrigin when a part has an origin that the sender cannot produce. Otherwise content
// that was read could become a signal by calling it something else.
func (r Record) Check(sender string) error {
	for index, part := range r.Parts {
		if !slices.Contains(origins[sender], part.Origin) {
			return fmt.Errorf("part %d of %s is %s: %w", index+1, sender, part.Origin, ErrOrigin)
		}
	}
	return nil
}

// Signals returns how many parts are signals to learn from.
func (r Record) Signals() int {
	number := 0
	for _, part := range r.Parts {
		if part.Origin != ContentRead {
			number++
		}
	}
	return number
}

// Ending returns how the run ended for the sender, or an empty text when it does not say.
func (r Record) Ending() string {
	ending := ""
	for _, part := range r.Parts {
		if part.Kind == outcome {
			ending = part.Code
		}
	}
	return ending
}

// Tool returns the tool of the run with its version, if it was exactly one.
func (r Record) Tool() (string, bool) {
	if len(r.ToolVersions) != 1 {
		return "", false
	}
	for name, version := range r.ToolVersions {
		return name + "/" + version, true
	}
	return "", false
}

// Objects returns the originals and statements that the run has read, each once.
func (r Record) Objects() []wire.ID {
	return each(r.Parts, func(part Part) wire.ID { return part.Object })
}

// Sources returns where these come from, each source once.
func (r Record) Sources() []string {
	return each(r.Parts, func(part Part) string { return part.Source })
}

// each returns the values that parts have, sorted and without repeats; the list is never nil.
func each[T ~string](parts []Part, value func(part Part) T) []T {
	found := map[T]struct{}{}
	for _, part := range parts {
		if one := value(part); one != "" {
			found[one] = struct{}{}
		}
	}
	list := slices.AppendSeq([]T{}, maps.Keys(found))
	slices.Sort(list)
	return list
}
