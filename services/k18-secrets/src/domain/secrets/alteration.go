// The two things that people change: they store a new value, and they destroy values (K18 LLD part 3,
// 4.2). The evidence chain has the entry before anything is stored (I-03).

package secrets

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// StandardOverlap is how many seconds the version before stays readable when nobody says anything else.
const StandardOverlap = 86400

// NewVersion is what a person stores (NewVersion of the contract).
type NewVersion struct {
	Kind    string         `json:"kind"`
	Value   string         `json:"value"`
	Expires wire.Timestamp `json:"expires,omitzero"`
	// Overlap is how many seconds the version before stays readable.
	Overlap int    `json:"overlap_s"`
	Reason  string `json:"reason"`
	// BasedOn is the number of the current version that the person has seen, zero when none was current. It
	// is nil when they do not say.
	BasedOn *int `json:"based_on,omitzero"`
}

// Misplaced returns the field that has the value although it is not protected like one, name or reason, or
// nothing. The evidence chain keeps the name and the hash of the reason for good, and everybody who manages
// secrets reads both. Case, spaces and line breaks make no difference.
func (v NewVersion) Misplaced(secret Secret) string {
	value := bare(v.Value)
	switch {
	case value == "":
		return ""
	case strings.Contains(bare(secret.Name), value):
		return "name"
	case strings.Contains(bare(v.Reason), value):
		return "reason"
	}
	return ""
}

// bare returns a text in lower case and without spaces and line breaks.
func bare(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), "")) }

// alteration is a change of one secret by a person while it is open.
type alteration struct {
	*Administration

	secret Secret
	book   Book
	// versions are all there are, the newest first, with their reasons.
	versions []Version
	by       wire.Pseudonym
	// reason is what the person has written, why the same as it is stored.
	reason string
	why    Text
}

// admits returns an error when a new value cannot be stored: it has expired, or the person has seen another
// current version than there is now.
func (a *alteration) admits(wanted NewVersion) error {
	if !wanted.Expires.IsZero() && wanted.Expires.Before(time.Now()) {
		return a.problems.New("invalid.request", problem.WithDetail("expires"))
	}
	if wanted.BasedOn == nil {
		return nil
	}
	number := 0
	if now := current(a.versions); now != nil {
		number = now.Number
	}
	if *wanted.BasedOn != number {
		return a.problems.New("conflict.changed_meanwhile")
	}
	return nil
}

// add makes a new value the current one. Its number is the next after the newest version that K18 has
// ever stored.
func (a *alteration) add(ctx context.Context, wanted NewVersion) error {
	if err := a.admits(wanted); err != nil {
		return err
	}
	added := Version{
		Number: 1, CreatedBy: a.by, Reason: a.reason, State: Current, Expires: wanted.Expires,
		Kind: wanted.Kind, Why: a.why,
	}
	if len(a.versions) > 0 {
		added.Number = a.versions[0].Number + 1
	}
	news := News{Secret: a.secret, Version: added.Number, Change: Creation}
	before := current(a.versions)
	if before != nil {
		news.Change = Rotation
	}
	var err error
	if added.Sealed, err = a.seals.SealValue(ctx, a.secret, added.Number, wanted.Value); err != nil {
		return err
	}
	entry := Entry{Secret: a.secret, Version: added.Number, Change: news.Change, ReasonHash: a.why.Hash}
	if added.Evidence, err = a.chain.Write(ctx, entry); err != nil {
		return err
	}
	added.Created = wire.Now()
	if before != nil {
		span := time.Duration(wanted.Overlap) * time.Second
		before.State, before.ReadableUntil = Overlap, wire.At(added.Created.Add(span))
		news.PreviousReadableUntil = before.ReadableUntil
		if err := a.book.Keep(ctx, *before); err != nil {
			return err
		}
	}
	if err := a.book.Keep(ctx, added); err != nil {
		return err
	}
	a.versions = slices.Insert(a.versions, 0, added)
	return a.book.Announce(ctx, news)
}

// destroy takes the value from the versions with the given numbers, or from all without any. Versions
// without a value stay as they are, and none becomes current instead.
func (a *alteration) destroy(ctx context.Context, numbers []int) error {
	if len(a.versions) == 0 {
		return a.problems.New("invalid.not_found")
	}
	for _, number := range numbers {
		if find(a.versions, number) == nil {
			return a.problems.New("invalid.not_found", problem.WithDetail("versions"))
		}
	}
	var chosen []*Version
	var entries []Entry
	for index := range a.versions {
		version := &a.versions[index]
		if version.State == Destroyed || len(numbers) > 0 && !slices.Contains(numbers, version.Number) {
			continue
		}
		chosen = append(chosen, version)
		entries = append(entries, Entry{
			Secret: a.secret, Version: version.Number, Change: Destruction, ReasonHash: a.why.Hash,
		})
	}
	if len(chosen) == 0 {
		return nil
	}
	if err := a.chain.WriteAll(ctx, entries); err != nil {
		return err
	}
	at := wire.Now()
	for _, version := range chosen {
		version.destroy(at)
		version.DestroyedBy, version.DestructionReason, version.WhyDestroyed = a.by, a.reason, a.why
		if err := a.book.Keep(ctx, *version); err != nil {
			return err
		}
		news := News{Secret: a.secret, Version: version.Number, Change: Destruction}
		if err := a.book.Announce(ctx, news); err != nil {
			return err
		}
	}
	return nil
}
