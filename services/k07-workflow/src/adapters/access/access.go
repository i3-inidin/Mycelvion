// Package access asks K03 who may start a workflow (K07 LLD 3; contract k03.decision.v1).
package access

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/library"
)

const (
	start = "workflow.start"
	// kind is that of the target. Its ID is workflow:<name>, as in a declaration of an agent (K11 LLD 2.5).
	kind = "workflow"
	// class is the data class of a definition: people of the area may know that it is there. Whoever asks what
	// they may start hands over nothing else, so it is also the class of the question.
	class = "internal"
	// atOnce is the number of resources that K03 decides in one call.
	atOnce = 1000
)

// K03 implements library.Rights.
type K03 struct {
	decisions *decision.Client
}

// New returns the rights that K03 decides about.
func New(decisions *decision.Client) *K03 {
	return &K03{decisions: decisions}
}

// MayStart implements library.Rights.
func (k *K03) MayStart(
	ctx context.Context, area wire.Area, entries []library.Entry,
) ([]library.Entry, error) {
	var allowed []library.Entry
	for some := range slices.Chunk(entries, atOnce) {
		targets := make([]decision.Resource, len(some))
		for index, entry := range some {
			targets[index] = decision.Resource{Type: "Target", ID: kind + ":" + entry.Name, Attributes: map[string]any{
				"area": area, "data_class": class, "kind": kind, "owner": entry.Owner,
			}}
		}
		decided, err := k.decisions.DecideBatch(ctx, decision.BatchQuestion{
			Action: start, Items: targets, DataClass: class,
		})
		if err != nil {
			return nil, err
		}
		for index, entry := range some {
			if decided.Results[index] {
				allowed = append(allowed, entry)
			}
		}
	}
	return allowed, nil
}
