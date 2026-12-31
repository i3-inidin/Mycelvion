// What K17 finds of its own entries, for a database that came back from a backup (K17 LLD 3.6).

package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// Said returns what K17 has written about requests and legal holds since a time. It reads all epochs, because what it
// has decided before a loss of the chain is still true. It knows them by their own identifiers, not by the number of
// an entry.
func (j *Journal) Said(ctx context.Context, since time.Time) (*losses.Said, error) {
	said := &losses.Said{}
	err := j.own.Since(ctx, "k17.request", since, func(entry evidence.Stored) error {
		var fields struct {
			Request wire.ID         `json:"request"`
			Kind    requests.Kind   `json:"kind"`
			Change  requests.Change `json:"change"`
		}
		if err := read(entry, &fields); err != nil {
			return err
		}
		said.Request(fields.Request, fields.Kind, fields.Change, origin(entry))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("entries about requests: %w", err)
	}
	err = j.own.Since(ctx, "k17.legal-hold", since, func(entry evidence.Stored) error {
		var fields struct {
			Hold   wire.ID      `json:"hold"`
			Change holds.Change `json:"change"`
		}
		if err := read(entry, &fields); err != nil {
			return err
		}
		said.Hold(fields.Hold, fields.Change, origin(entry))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("entries about legal holds: %w", err)
	}
	return said, nil
}

// read returns the fields of an entry.
func read(entry evidence.Stored, into any) error {
	if err := json.Unmarshal(entry.Fields, into); err != nil {
		return fmt.Errorf("entry %d of epoch %d: %w", entry.Sequence, entry.Epoch, err)
	}
	return nil
}

// origin returns where an entry stands and who has caused it.
func origin(entry evidence.Stored) losses.Origin {
	return losses.Origin{At: entry.Time.Time, Area: entry.Area, By: entry.Principal, Entry: entry.Reference()}
}
