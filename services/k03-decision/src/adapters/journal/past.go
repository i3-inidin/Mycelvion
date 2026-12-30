// Decisions that were made before, read back from the evidence chain.

package journal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/review"
)

// Written finds the entries that K03 has written in a run; evidence.Reader does.
type Written interface {
	OfRun(ctx context.Context, run wire.ID, kind string, from uint64, take func(entry evidence.Stored) error) error
}

// Past implements review.Chain.
type Past struct {
	Written Written
}

// errEnough ends a search before its end.
var errEnough = errors.New("enough")

// OfRun implements review.Chain. An entry that cannot be read is an error, because without it the list
// would hide a decision.
func (p Past) OfRun(ctx context.Context, run wire.ID, from uint64, take func(past review.Past) bool) error {
	err := p.Written.OfRun(ctx, run, accessType, from, func(entry evidence.Stored) error {
		past, err := readBack(entry)
		if err != nil {
			return fmt.Errorf("entry %d in the evidence chain: %w", entry.Sequence, err)
		}
		if !take(past) {
			return errEnough
		}
		return nil
	})
	if errors.Is(err, errEnough) {
		return nil
	}
	return err
}

// readBack returns the decision an entry is about.
func readBack(entry evidence.Stored) (review.Past, error) {
	var fields access
	if err := json.Unmarshal(entry.Fields, &fields); err != nil {
		return review.Past{}, err
	}
	isAllowed := fields.Decision == allowed
	if fields.ID == "" || isAllowed != (fields.Step == 0) {
		return review.Past{}, errors.New("not the entry of a decision")
	}
	return review.Past{
		Finding: decision.Finding{Allowed: isAllowed, Step: fields.Step, Reason: fields.Reason, Rules: fields.Rules},
		ID:      fields.ID, Time: entry.Time, Area: entry.Area, Principal: entry.Principal, Actor: entry.Actor,
		Action: fields.Action, Resource: fields.Resource, PolicyVersion: fields.PolicyVersion,
		Evidence: entry.Reference(),
	}, nil
}
