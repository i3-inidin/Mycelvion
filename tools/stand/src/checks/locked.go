// How the evidence chain goes on after a halt of its key for checkpoints (K13 LLD 4.1, K18 LLD 4.7).

package checks

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	checkpointKey = "k13.checkpoint"
	// replacing bounds how long K18 may take to lock a key and to make the next one: it looks for halted keys
	// every 5 s, and others read the keys again within a minute (K18 LLD 4.7).
	replacing = 90 * time.Second
)

// Locked halts both keys for checkpoints, as somebody does after a leak, and starts both units of K13 while the
// last checkpoint is still one by the locked keys. Nobody has signed it again then, so K13 has to ask K18 whether
// it is genuine. Afterwards the new keys sign, and the evidence chain says why.
func Locked(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	calls := callers{stand: stand, units: units}
	if err := errors.Join(stand.Ready(ctx), calls.released(ctx)); err != nil {
		return fmt.Errorf("the platform is not ready before: %w", err)
	}
	began := time.Now()
	operator, err := calls.user(ctx, "halt-operators-1", haltContract)
	if err != nil {
		return err
	}
	old, err := calls.signingKeys(ctx)
	if err != nil {
		return err
	}
	if err := stand.Kill(ctx, "k13-checkpoint"); err != nil {
		return err
	}
	err = calls.replaced(ctx, operator, old)
	// Whatever went wrong, both come back, so that the next look at the stand shows only what is wrong.
	err = errors.Join(err, stand.Kill(ctx, "k13"), stand.Revive(ctx, "k13-checkpoint", "k13"))
	if err != nil {
		return fmt.Errorf("the keys %q are halted: %w", old, err)
	}
	if err := errors.Join(stand.Ready(ctx), calls.released(ctx)); err != nil {
		return fmt.Errorf("K13 starts after a checkpoint by a locked key: %w", err)
	}
	run, err := calls.asked(ctx, "model-admins-1", "")
	if err != nil {
		return fmt.Errorf("somebody who may add a provider: %w", err)
	}
	last, err := calls.found(ctx, run, done)
	if err != nil {
		return err
	}
	return errors.Join(calls.confirmed(ctx, last), calls.changed(ctx, began, old))
}

// signingKeys returns the references of the two keys that sign checkpoints now.
func (c callers) signingKeys(ctx context.Context) ([]string, error) {
	// A client of its own, because one remembers the keys for a while.
	service, err := c.keyService(ctx, "k15", nil)
	if err != nil {
		return nil, err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	published, err := service.KeySet(ctx, checkpointKey)
	if err != nil {
		return nil, err
	}
	classical, hasClassical := published.Active(jose.EdDSA)
	postQuantum, hasPostQuantum := published.Active(jose.MLDSA65)
	if !hasClassical || !hasPostQuantum {
		return nil, fmt.Errorf("K18 has no two keys that sign with %s", checkpointKey)
	}
	return []string{classical.KeyID, postQuantum.KeyID}, nil
}

// replaced lets somebody halt keys and waits until K18 signs with others. Then the halts are released again; a
// key that signs stays locked all the same.
func (c callers) replaced(ctx context.Context, operator *user, old []string) error {
	halted := make([]wire.ID, len(old))
	for index, key := range old {
		var ordered struct {
			ID    wire.ID `json:"id"`
			State string  `json:"state"`
		}
		err := operator.call(ctx, "operations", "orderHalt", single(map[string]any{
			"scope": "key", "target": key, "effect": "stop", "reason": map[string]string{"code": "test"},
		}), &ordered)
		if err := inState(ordered.State, "active", err); err != nil {
			return fmt.Errorf("a halt of the key %s: %w", key, err)
		}
		halted[index] = ordered.ID
	}
	err := until(ctx, replacing, func() error {
		now, err := c.signingKeys(ctx)
		if err == nil && slices.ContainsFunc(now, func(key string) bool { return slices.Contains(old, key) }) {
			err = fmt.Errorf("K18 still signs with %q", now)
		}
		return err
	})
	faults := []error{err}
	for _, id := range halted {
		faults = append(faults, operator.releases(ctx, id))
	}
	return errors.Join(faults...)
}

// releases ends a halt as somebody does who looks at it first and then says which revision they have seen.
func (u *user) releases(ctx context.Context, id wire.ID) error {
	var halt struct {
		State    string `json:"state"`
		Revision int    `json:"revision"`
	}
	path := map[string]string{"halt": string(id)}
	if err := u.call(ctx, "operations", "getHalt", client.Input{Path: path}, &halt); err != nil {
		return err
	}
	body := map[string]any{"justification": justice, "observation_minutes": 1, "revision": halt.Revision}
	err := u.call(ctx, "operations", "releaseHalt", client.Input{Path: path, Body: body}, &halt)
	return inState(halt.State, "observation", err)
}

// changed checks that the evidence chain says since when other keys sign its checkpoints, and instead of which.
func (c callers) changed(ctx context.Context, since time.Time, old []string) error {
	calls, err := c.client(ctx, "k13", evidenceContract, nil)
	if err != nil {
		return err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	var page struct {
		Entries []struct {
			Fields struct {
				Locked    []string `json:"locked_keys"`
				Keys      []string `json:"keys"`
				Confirmed bool     `json:"confirmed"`
			} `json:"fields"`
		} `json:"entries"`
	}
	query := url.Values{"type": {"system.checkpoint_key"}, "from": {wire.At(since).String()}}
	// The entry follows the checkpoint through the outbox of the unit.
	return until(ctx, confirming, func() error {
		if _, err := calls.Call(ctx, "searchEntries", client.Input{Query: query}, &page); err != nil {
			return err
		}
		if len(page.Entries) != 1 {
			return fmt.Errorf("%d entries about a new key for checkpoints", len(page.Entries))
		}
		said := page.Entries[0].Fields
		if !said.Confirmed || len(said.Keys) != len(old) || len(said.Locked) != len(old) ||
			slices.ContainsFunc(old, func(key string) bool { return !slices.Contains(said.Locked, key) }) {
			return fmt.Errorf("the entry about the new keys says %+v, and %q were locked", said, old)
		}
		fmt.Printf("checkpoints are signed with %q now, and no longer with %q\n", said.Keys, said.Locked)
		return nil
	})
}
