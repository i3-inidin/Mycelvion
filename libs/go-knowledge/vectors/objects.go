// What an index holds, whether the metadata know it or not.

package vectors

import (
	"context"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Objects returns the objects and statements of some of the vectors: of as many vectors as the limit says, from a
// place on or from the beginning. An object can come again with the next ones. Their place is empty at the end.
// That the partition has no collection is no error.
func (i *Index) Objects(
	ctx context.Context, in knowledge.Partition, from wire.ID, limit int,
) (found []wire.ID, next wire.ID, err error) {
	there, err := i.exists(ctx, in)
	if err != nil || !there {
		return nil, "", err
	}
	wanted := map[string]any{"limit": limit, "with_payload": []string{"object"}, "with_vector": false}
	if from != "" {
		wanted["offset"] = from
	}
	held, err := ask[struct {
		Points []struct {
			Payload struct {
				Object wire.ID `json:"object"`
			} `json:"payload"`
		} `json:"points"`
		Next *wire.ID `json:"next_page_offset"`
	}](ctx, i, http.MethodPost, place(in)+"/points/scroll", wanted)
	if err != nil {
		return nil, "", err
	}
	for _, point := range held.Points {
		found = append(found, point.Payload.Object)
	}
	slices.Sort(found)
	if held.Next != nil {
		next = *held.Next
	}
	return slices.Compact(found), next, nil
}
