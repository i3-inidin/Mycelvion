// What happens after a backup and before it is put back, and what is left of it then (K18 LLD 6.2).

package checks

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	featuresContract = "k18.features.v1"

	// unused is a feature that no unit of the stand uses, so nothing else notices that it is on for a while.
	unused = "front.call-recording"
	// occasion is the reason that people give for all of this.
	occasion = "The stand looks at what is left after a restore."
	// ending bounds how long K18 takes after a halt for what it could not destroy during it. An instance goes on
	// with it when a minute has passed since it was begun.
	ending = 2 * time.Minute
)

// afterBackup is something that somebody has done after the backup and that a restore must not undo.
type afterBackup struct {
	name string
	// do does it, or does it again. done reports whether it is in effect.
	do   func(ctx context.Context) error
	done func(ctx context.Context) (bool, error)
	// repeated says that the platform does it again by itself as long as the evidence chain has it.
	repeated bool
	// locked checks before the release that nobody can use it, where the unit goes on during a halt and does
	// again only a part of it before the end of the halt.
	locked func(ctx context.Context) error
	// atSource says that it is done again because the source of the document has it, whatever is lost.
	atSource bool
}

// changes prepares everything, so that it is in the backup, and returns what then happens to it.
func (c callers) changes(ctx context.Context) ([]afterBackup, error) {
	var (
		made   []afterBackup
		faults []error
	)
	for _, prepare := range []func(context.Context) (afterBackup, error){
		c.switchedOff, c.destroyed, c.forgotten, c.removed, c.leftAgain, c.unsealed,
	} {
		one, err := prepare(ctx)
		if err != nil {
			faults = append(faults, fmt.Errorf("prepare that %s: %w", one.name, err))
		}
		made = append(made, one)
	}
	return made, errors.Join(faults...)
}

// asks is what somebody asks of one unit.
type asks func(ctx context.Context, operation string, input client.Input, answer any) error

// visits lets somebody ask a unit. They sign in every time, because some orders need a new sign-in, and because a
// restore loses sessions.
func (c callers) visits(name, contract string) asks {
	return func(ctx context.Context, operation string, input client.Input, answer any) error {
		who, err := c.user(ctx, name, contract)
		if err != nil {
			return err
		}
		return who.call(ctx, "operations", operation, input, answer)
	}
}

// switchedOff switches a feature on. Later somebody switches it off.
func (c callers) switchedOff(ctx context.Context) (afterBackup, error) {
	about, administrator := map[string]string{"feature": unused}, c.visits("feature-admins-1", featuresContract)
	one := afterBackup{name: "a feature is switched off", repeated: true}
	one.do = func(ctx context.Context) error {
		return administrator(ctx, "deactivateFeature", client.Input{
			Path: about, Body: map[string]any{"areas": []string{home}, "reason": occasion},
		}, nil)
	}
	one.done = func(ctx context.Context) (bool, error) {
		var found struct {
			States []struct {
				State string `json:"state"`
			} `json:"states"`
		}
		err := administrator(ctx, "getFeature", client.Input{Path: about}, &found)
		return err == nil && (len(found.States) == 0 || found.States[0].State == "off"), err
	}
	var asked struct {
		ID     string    `json:"id"`
		Hash   wire.Hash `json:"warning_hash"`
		Phrase string    `json:"phrase"`
	}
	input := client.Input{Path: about, Body: map[string]any{"areas": []string{home}}}
	if err := administrator(ctx, "prepareActivation", input, &asked); err != nil {
		return one, err
	}
	return one, administrator(ctx, "confirmActivation", client.Input{
		Path: map[string]string{"feature": unused, "challenge": asked.ID},
		Body: map[string]any{
			"phrase": asked.Phrase, "warning_hash": asked.Hash, "reason": occasion,
			"jurisdictions": []string{"EE"}, "operator_responsibility": true,
		},
	}, nil)
}

// destroyed stores a credential for K11. Later somebody destroys it.
func (c callers) destroyed(ctx context.Context) (afterBackup, error) {
	about := map[string]string{"owner": "k11", "name": place}
	administrator := c.visits("secret-admins-1", vaultContract)
	one := afterBackup{name: "a credential is destroyed", repeated: true}
	one.do = func(ctx context.Context) error {
		body := map[string]any{"reason": occasion}
		return administrator(ctx, "destroySecretVersions", client.Input{Path: about, Body: body}, nil)
	}
	one.done = func(ctx context.Context) (bool, error) {
		var found struct {
			Versions []struct {
				State string `json:"state"`
			} `json:"versions"`
		}
		err := administrator(ctx, "getSecret", client.Input{Path: about}, &found)
		return err == nil && len(found.Versions) == 1 && found.Versions[0].State == "destroyed", err
	}
	return one, administrator(ctx, "putSecretVersion", client.Input{Path: about, Body: map[string]any{
		"kind": "other", "value": rand.Text(), "reason": occasion,
	}}, nil)
}

// forgotten begins a conversation with the assistant. Later its person deletes it.
func (c callers) forgotten(ctx context.Context) (afterBackup, error) {
	var begun struct {
		ID string `json:"id"`
	}
	person := c.visits("staff-1", assistantContract)
	about := func() client.Input { return client.Input{Path: map[string]string{"conversation": begun.ID}} }
	one := afterBackup{name: "a conversation is deleted", repeated: true}
	one.do = func(ctx context.Context) error { return person(ctx, "deleteConversation", about(), nil) }
	one.done = func(ctx context.Context) (bool, error) {
		err := person(ctx, "getConversation", about(), nil)
		if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
			return true, nil
		}
		return false, err
	}
	begin := client.Input{Body: map[string]string{"language": "en"}}
	return one, person(ctx, "startConversation", begin, &begun)
}

// removed puts a second file into the source of the knowledge check and waits until people find it. Later the
// file is gone, and K09 has to notice that.
func (c callers) removed(ctx context.Context) (afterBackup, error) {
	const name = handbook + "/supper.txt"
	finds := func(ctx context.Context) ([]wire.ID, error) {
		who, err := c.reader(ctx, "staff-1")
		if err != nil {
			return nil, err
		}
		return who.finds(ctx, false)
	}
	var passage wire.ID
	one := afterBackup{name: "a document is deleted at its source", repeated: true, atSource: true}
	one.done = func(ctx context.Context) (bool, error) {
		found, err := finds(ctx)
		return err == nil && !slices.Contains(found, passage), err
	}
	one.do = func(ctx context.Context) error {
		if err := c.stand.Take(filesConnector, "FILES_DIR", name); err != nil {
			return err
		}
		return until(ctx, learning, func() error { return isDone(one.done(ctx)) })
	}
	before, err := finds(ctx)
	if err != nil {
		return one, err
	}
	text := []byte("The " + subject + " serves supper on Thursdays, says " + rand.Text() + ".\n")
	if err := c.stand.Give(filesConnector, "FILES_DIR", name, text); err != nil {
		return one, err
	}
	return one, until(ctx, learning, func() error {
		found, err := finds(ctx)
		further := slices.DeleteFunc(found, func(id wire.ID) bool { return slices.Contains(before, id) })
		if err == nil && len(further) != 1 {
			return fmt.Errorf("%d new passages are found and not one", len(further))
		}
		if err == nil {
			passage = further[0]
		}
		return err
	})
}

// leftAgain signs somebody in. Later they sign out. K02 does not compare its database with the evidence chain,
// so a restore undoes that whatever the chain has.
func (c callers) leftAgain(ctx context.Context) (afterBackup, error) {
	one := afterBackup{name: "somebody signs out"}
	started, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	who, err := c.signIn(started, "staff-2")
	if err != nil {
		return one, err
	}
	one.do = who.signOut
	one.done = func(ctx context.Context) (bool, error) {
		ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
		defer end()
		_, _, err := who.Token(ctx, callctx.Call{}, "k10")
		if turnedAway(err) {
			return true, nil
		}
		return false, err
	}
	return one, nil
}

// unsealed creates the ring of an external party, as K13 does. Later K13 has it destroyed. A restore brings the ring
// back with the key store, and K18 has to lock it before the release and to destroy it after it (K18 LLD 6.2).
func (c callers) unsealed(ctx context.Context) (afterBackup, error) {
	one := afterBackup{name: "the ring of an external party is destroyed", repeated: true}
	as := func(ctx context.Context, do func(context.Context, *keys.Service) error) error {
		ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
		defer end()
		own, err := c.keyService(ctx, "k13", nil)
		if err != nil {
			return err
		}
		return do(ctx, own)
	}
	var (
		ring keys.Ring
		kept sealed
	)
	one.do = func(ctx context.Context) error {
		return as(ctx, func(ctx context.Context, own *keys.Service) error { return c.end(ctx, own, ring) })
	}
	one.locked = func(ctx context.Context) error {
		return until(ctx, arriving, func() error {
			return expected(as(ctx, kept.open), "k18.forbidden.state")
		})
	}
	one.done = func(ctx context.Context) (bool, error) {
		opens := false
		err := until(ctx, ending, func() error {
			err := as(ctx, kept.open)
			if opens = err == nil; opens {
				return nil
			}
			return expected(err, "k18.forbidden.destroyed")
		})
		return err == nil && !opens, err
	}
	return one, as(ctx, func(ctx context.Context, own *keys.Service) (err error) {
		ring, kept, err = external(ctx, own)
		return err
	})
}

// isDone returns an error unless something is in effect.
func isDone(done bool, err error) error {
	if err == nil && !done {
		err = errors.New("it is not in effect")
	}
	return err
}

// ledger returns the epoch of the action tokens. Those of an earlier one count nowhere any more (K19 LLD 6).
func (c callers) ledger(ctx context.Context) (epoch int64, err error) {
	calls, err := c.client(ctx, "k11", "k19.action-token.v1", nil)
	if err != nil {
		return 0, err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("system.revocations"))
	defer end()
	var state struct {
		Epoch int64 `json:"epoch"`
	}
	_, err = calls.Call(ctx, "listRevocations", client.Input{}, &state)
	return state.Epoch, err
}
