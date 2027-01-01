// Publishing: what has passed its tests becomes a version in K04 (K08 LLD 5).

package runs

import (
	"context"
	"encoding/json/jsontext"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// Publication is what somebody wants to publish (Publication in the contract).
type Publication struct {
	Version string  `json:"version"`
	Run     wire.ID `json:"test_run"`
	Note    string  `json:"change_note"`
}

// Published is the version that a draft has become (Published in the contract).
type Published struct {
	Entry   wire.ID   `json:"entry"`
	Version string    `json:"version"`
	Hash    wire.Hash `json:"manifest_hash"`
	Run     wire.ID   `json:"test_run"`
}

// NewVersion is a version for K04.
type NewVersion struct {
	Published
	Manifest jsontext.Value
	Note     string
}

// allows reports whether the run lets a draft be published: it has passed with every case, and the draft is
// still what it has tested.
func (r *Run) allows(draft drafts.Draft) bool {
	return r.Draft == draft.ID && r.Subject == string(draft.StateHash) && r.Reason == Publish && r.State == Passed
}

// Publish registers a draft as a version of its agent. The key is that of the request: when it comes again, K04
// does not register the version a second time.
func (r *Runs) Publish(
	ctx context.Context, book Book, key string, id wire.ID, wanted Publication,
) (Published, error) {
	draft, err := r.drafts.Unpublished(ctx, book, id)
	if err != nil {
		return Published{}, err
	}
	run, err := book.Run(ctx, wanted.Run)
	if err != nil {
		return Published{}, err
	}
	if run == nil || !run.allows(draft) {
		return Published{}, refusal.New(refusal.NotPassed,
			"test_run: it has not passed with every case and with the draft as it is now")
	}
	made := Published{Entry: draft.Entry, Version: wanted.Version, Hash: draft.ManifestHash, Run: run.ID}
	there, err := r.isRegistered(ctx, made)
	if err != nil {
		return Published{}, err
	}
	if !there {
		if err := r.stillHas(ctx, draft, run); err != nil {
			return Published{}, err
		}
		if err := r.Registry.Publish(ctx, key, NewVersion{made, draft.Manifest, wanted.Note}); err != nil {
			return Published{}, err
		}
	}
	draft.Published, draft.Updated = wanted.Version, wire.Now()
	if err := book.SaveDraft(ctx, draft); err != nil {
		return Published{}, err
	}
	return made, book.AnnounceVersion(ctx, made)
}

// isRegistered reports whether K04 has a version already, with this content and from this run. Then an earlier
// attempt broke off after K04 had taken it, and publishing goes on from there, whatever has happened to the tools
// since.
func (r *Runs) isRegistered(ctx context.Context, wanted Published) (bool, error) {
	there, err := r.Registry.Version(ctx, wanted.Entry, wanted.Version)
	return there != nil && there.TestRun == wanted.Run && there.Hash == wanted.Hash, err
}

// stillHas returns nil when the agent would get the same tools now as in its tests, and may do with them what its
// definition names.
func (r *Runs) stillHas(ctx context.Context, draft drafts.Draft, run *Run) error {
	admitted, err := r.drafts.Tools(ctx, draft)
	if err != nil {
		return err
	}
	if !slices.Equal(tools.Versions(admitted), tools.Versions(run.Plan.Tools)) {
		return refusal.New(refusal.NotPassed,
			"test_run: other versions of the tools of the agent are admitted now than in the test run")
	}
	return nil
}
