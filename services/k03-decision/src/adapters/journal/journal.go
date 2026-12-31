// Package journal writes decisions into the evidence chain (K03 LLD 3.1, step 7; evidence types
// f.access and k03.decision.batch), and the steps of policy sets (5.2).
package journal

import (
	"context"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

const (
	// accessType is the type of the entry for a decision about one resource, and allowed and denied are the
	// results in it.
	accessType = "f.access"
	allowed    = "allowed"
	denied     = "denied"

	// maxReference is the length of a reference in an entry (K13 LLD 2.2).
	maxReference = 256
)

// Writer writes an entry and returns when it is durable; evidence.Writer does.
type Writer interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Journal implements decision.Evidence and lifecycle.Evidence.
type Journal struct {
	Chain Writer
}

// access has the fields of f.access.
type access struct {
	ID            wire.ID         `json:"decision_id"`
	Decision      string          `json:"decision"`
	Action        string          `json:"action"`
	Step          decision.Step   `json:"step,omitzero"`
	Rules         []string        `json:"rules,omitempty"`
	PolicyVersion string          `json:"policy_version"`
	Reason        decision.Reason `json:"reason,omitzero"`
	Resource      string          `json:"resource"`
	Delegation    wire.ID         `json:"delegation,omitzero"`
}

// batch has the fields of k03.decision.batch.
type batch struct {
	ID            wire.ID         `json:"decision_id"`
	Action        string          `json:"action"`
	Items         int             `json:"items"`
	Allowed       int             `json:"allowed"`
	ItemsHash     wire.Hash       `json:"items_hash"`
	Step          decision.Step   `json:"step,omitzero"`
	Reason        decision.Reason `json:"reason,omitzero"`
	PolicyVersion string          `json:"policy_version"`
	Delegation    wire.ID         `json:"delegation,omitzero"`
}

// Record writes one entry for a decision, however many resources it is about.
func (j Journal) Record(ctx context.Context, made decision.Decision) (wire.EvidenceRef, error) {
	entry := evidence.Entry{Type: accessType, Key: string(made.ID), Fields: single(made)}
	if made.Question.Batch {
		fields, err := many(made)
		if err != nil {
			return wire.EvidenceRef{}, err
		}
		entry.Type, entry.Fields = "k03.decision.batch", fields
	}
	return j.Chain.Write(ctx, entry)
}

// single returns the fields for a decision about one resource.
func single(made decision.Decision) access {
	finding := made.Findings[0]
	fields := access{
		ID: made.ID, Decision: denied, Action: made.Question.Action, Step: finding.Step, Rules: finding.Rules,
		PolicyVersion: made.PolicyVersion, Reason: finding.Reason, Resource: reference(made.Question.Resources[0]),
		Delegation: made.Delegation,
	}
	if finding.Allowed {
		fields.Decision = allowed
	}
	return fields
}

// many returns the fields for a decision about many resources. The hash covers which of them were
// allowed, so whoever has the answer can prove what it was (K03 LLD 7).
func many(made decision.Decision) (batch, error) {
	fields := batch{
		ID: made.ID, Action: made.Question.Action, Items: len(made.Findings), PolicyVersion: made.PolicyVersion,
		Delegation: made.Delegation,
	}
	if common, all := made.Common(); all {
		fields.Step, fields.Reason = common.Step, common.Reason
	}
	results := make([][2]any, len(made.Findings))
	for index, finding := range made.Findings {
		results[index] = [2]any{made.Question.Resources[index].ID, finding.Allowed}
		if finding.Allowed {
			fields.Allowed++
		}
	}
	text, err := wire.Canonical(results)
	if err != nil {
		return batch{}, fmt.Errorf("hash of the results: %w", err)
	}
	fields.ItemsHash = wire.SHA256(text)
	return fields, nil
}

// reference names a resource as <type>/<id>. Characters that a reference cannot have are written as
// %XX. An ID that is too long is replaced by its hash, with which it can still be compared.
func reference(resource decision.Resource) string {
	var text strings.Builder
	text.WriteString(resource.Type + "/")
	for _, each := range []byte(resource.ID) {
		if isPlain(each) {
			text.WriteByte(each)
		} else {
			fmt.Fprintf(&text, "%%%02X", each)
		}
	}
	if text.Len() <= maxReference {
		return text.String()
	}
	return resource.Type + "@" + string(wire.SHA256([]byte(resource.ID)))
}

// isPlain reports whether a reference can have a character as it is.
func isPlain(char byte) bool {
	switch {
	case 'a' <= char && char <= 'z', 'A' <= char && char <= 'Z', '0' <= char && char <= '9':
		return true
	}
	return strings.IndexByte("._:/#+~=-", char) >= 0
}
