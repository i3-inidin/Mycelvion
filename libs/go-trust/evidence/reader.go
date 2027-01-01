// The entries a component has written itself. After a restore they tell what its database has lost, and
// for a run what the component has done or decided in it.

package evidence

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// pageSize is the number of entries asked for in one call.
const pageSize = 500

// ErrEpoch means that K13 has lost entries and begun a new epoch (K13 LLD 6.1). What a component has read before
// can be lost there, so it has to begin again with an empty Mark.
var ErrEpoch = errors.New("the evidence chain has begun a new epoch")

// ErrWriter means that an entry of an exact type comes from somebody who may not write it. K13 takes none like
// this. A component acts upon such entries, so none of the answer is given back, and the reading ends there every
// time until people have looked at it (README, "An entry of somebody else").
var ErrWriter = errors.New("this unit may not write the type")

// ErrVersion means that an entry has a version of its type that this release does not know, because a later
// one has written it. The next version is known (K13 LLD 2.2). What the entry says is not certain, so none of the
// answer is given back either.
var ErrVersion = errors.New("this release does not know the version of the type")

// Reader finds entries of the component (K13 LLD 5.1).
type Reader struct{ calls *client.Client }

// NewReader returns a reader. The client is one for Provider without tokens: with its certificate
// alone a component finds only its own entries.
func NewReader(calls *client.Client) *Reader {
	return &Reader{calls}
}

// Stored is an entry in the chain.
type Stored struct {
	// Epoch is that of the tree in which Sequence counts (K13 LLD 6.1).
	Epoch    uint64         `json:"epoch"`
	Sequence uint64         `json:"sequence"`
	Run      wire.ID        `json:"run"`
	Leaf     wire.Hash      `json:"leaf"`
	Time     wire.Timestamp `json:"time"`
	// Version is that of the type with which the entry was written. Entries stay when a type changes, so whoever acts
	// upon them has to read every version up to the current one. The reader gives back no other.
	Version int `json:"version"`
	// Source is the name in the certificate of the unit that wrote the entry, in its URI form.
	Source string `json:"source"`
	// Area, Principal and Actor are those of the token with which the entry was written.
	Area      wire.Area      `json:"area"`
	Principal wire.Pseudonym `json:"principal"`
	Actor     wire.Pseudonym `json:"actor"`
	// Fields has the fields of the type as a JSON object.
	Fields jsontext.Value `json:"fields"`
}

// Reference returns the place of the entry.
func (s Stored) Reference() wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: s.Sequence, Hash: s.Leaf}
}

// writer returns the workload that wrote the entry, or an empty text when Source is not the name of one.
func (s Stored) writer() string {
	source, err := url.Parse(s.Source)
	if err != nil {
		return ""
	}
	name, err := identity.ParseName(source)
	if err != nil {
		return ""
	}
	return name.Component
}

// Mark is how far a component has read the entries of a type. The zero value is the beginning of the chain.
type Mark struct {
	// current is the epoch that took entries when the reading began, epoch the one to read next.
	current, epoch uint64
	// next is the lowest number there that was not read yet.
	next uint64
}

// Epoch returns the epoch that took entries when the reading began, or zero when nothing was read yet. Entries of
// earlier ones are from before a loss.
func (m Mark) Epoch() uint64 {
	return m.current
}

// pass gives take the entries of an answer and moves the mark behind each one, and behind what K13 has looked at.
func (m *Mark) pass(found answer, take func(entry Stored) error) error {
	for _, entry := range found.Entries {
		if err := take(entry); err != nil {
			return err
		}
		m.next = entry.Sequence + 1
	}
	if found.Next != nil {
		m.next = *found.Next + 1
	}
	return nil
}

// Since gives take every entry of a type since a time, in their order and over all epochs, and ends with the first
// error. It is for a component that repeats what its database has lost: what it has proven before a loss of the
// chain is still true. The numbers of two epochs are the same, so it has to know what an entry is about by its own
// identifiers, or the entry itself by its leaf. When K13 begins an epoch during the reading, the entries of that one
// come the next time.
func (r *Reader) Since(ctx context.Context, kind string, since time.Time, take func(entry Stored) error) error {
	_, err := r.walk(ctx, url.Values{"type": {kind}, "from": {wire.At(since).String()}}, Mark{}, take)
	return err
}

// Epoch returns the epoch that takes entries now. Kind is a type that the component writes. Whoever keeps the epoch
// in its database finds at the next start that the chain has lost entries since, also when the database comes from
// the same backup and fits what is left of them (K13 LLD 6.1).
func (r *Reader) Epoch(ctx context.Context, kind string) (uint64, error) {
	ctx, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	// Only the epoch of the answer counts, so the question is for as few entries as possible.
	found, err := r.page(ctx, url.Values{"type": {kind}, "from": {wire.Now().String()}}, Mark{})
	return found.Epoch, err
}

// Each gives take every entry of a type since a time, in their order, and ends with the first error. It reads the
// current epoch only, for a component that compares the numbers of entries, or that concludes something from an
// entry that is missing: another epoch has the same numbers, and what is missing there can be lost. The K13 LLD
// (5.1) says which component needs which epochs. The component asks for itself, also during the call of a person,
// whose token would find other entries.
func (r *Reader) Each(ctx context.Context, kind string, since time.Time, take func(entry Stored) error) error {
	return r.within(ctx, url.Values{"type": {kind}, "from": {wire.At(since).String()}}, 0, take)
}

// After gives take every entry of a type that follows a mark, in their order and over all epochs, and returns the
// next mark. So a component that has read them once learns with one short question what has been added. After an
// error the mark is behind the last entry that was taken. It returns ErrEpoch when K13 has begun an epoch since.
// The numbers of two epochs are the same, so only the leaf tells one entry from every other.
func (r *Reader) After(ctx context.Context, kind string, mark Mark, take func(entry Stored) error) (Mark, error) {
	// A component that names no run has to name a time. Here only the place counts, not a clock.
	query := url.Values{"type": {kind}, "from": {wire.At(time.Unix(0, 0)).String()}}
	return r.walk(ctx, query, mark, take)
}

// OfRun gives take every entry of a type in a run, in their order. It begins at a place in the current epoch, so
// that a long run can be read in parts, and ends with the first error.
func (r *Reader) OfRun(
	ctx context.Context, run wire.ID, kind string, from uint64, take func(entry Stored) error,
) error {
	return r.within(ctx, url.Values{"run": {string(run)}, "type": {kind}}, from, take)
}

// within gives take what a search finds in the current epoch, beginning at a place there.
func (r *Reader) within(ctx context.Context, query url.Values, from uint64, take func(entry Stored) error) error {
	// Somebody can be behind the run, but the component reads for itself: K13 decides by its certificate.
	ctx, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	at := Mark{next: from}
	for {
		found, err := r.page(ctx, query, at)
		if err != nil {
			return err
		}
		at.epoch = found.Epoch
		if err := at.pass(found, take); err != nil || found.Next == nil {
			return err
		}
	}
}

// walk gives take what a search finds behind a mark, epoch by epoch up to the current one.
func (r *Reader) walk(
	ctx context.Context, query url.Values, at Mark, take func(entry Stored) error,
) (Mark, error) {
	ctx, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	// Without a word about the epoch K13 answers for the current one. Nearly always that is the one to read.
	found, err := r.page(ctx, query, Mark{next: at.next})
	if err != nil {
		return at, err
	}
	if at.current != 0 && at.current != found.Epoch {
		return at, ErrEpoch
	}
	at.current, at.epoch = found.Epoch, max(at.epoch, 1)
	if at.epoch != at.current {
		found, err = r.page(ctx, query, at)
	}
	for err == nil {
		if err := at.pass(found, take); err != nil {
			return at, err
		}
		switch {
		case found.Next != nil:
		case at.epoch == at.current:
			return at, nil
		default:
			at.epoch, at.next = at.epoch+1, 0
		}
		found, err = r.page(ctx, query, at)
	}
	return at, err
}

// answer is what K13 finds in an epoch.
type answer struct {
	Epoch   uint64   `json:"epoch"`
	Entries []Stored `json:"entries"`
	Next    *uint64  `json:"next_after"`
}

// check returns an error when somebody has written an entry of an exact type who may not, or when an entry has an
// unknown version.
func (a answer) check(name string) error {
	newest := Types.NewestVersion(name)
	if newest == 0 {
		return fmt.Errorf("type %.80q of entries is not in the catalogue", name)
	}
	for _, entry := range a.Entries {
		var reason error
		kind := versionOf(name, entry.Version)
		switch {
		case kind.Exact && !kind.AllowsWriter(entry.writer()):
			reason = ErrWriter
		case entry.Version < 1 || entry.Version > newest:
			reason = fmt.Errorf("version %d: %w", entry.Version, ErrVersion)
		default:
			continue
		}
		return fmt.Errorf("entry %d of epoch %d, type %s, by %.200q, hash %s: %w",
			entry.Sequence, a.Epoch, name, entry.Source, entry.Leaf, reason)
	}
	return nil
}

// versionOf returns a type as an entry of a version has to be. The catalogue has the version that this release writes
// and the next one. An older one had no other writers, because an exact type keeps those that it has.
func versionOf(name string, version int) *contract.EvidenceType {
	if own, known := Types.EvidenceVersion(name, version); known {
		return own
	}
	if written, known := Types.EvidenceType(name); known {
		return written
	}
	newest, _ := Types.EvidenceVersion(name, Types.NewestVersion(name))
	return newest
}

// page asks for the entries behind a mark, or for those of the current epoch when the mark names none.
func (r *Reader) page(ctx context.Context, query url.Values, at Mark) (answer, error) {
	query = maps.Clone(query)
	query.Set("limit", strconv.Itoa(pageSize))
	if at.next > 0 {
		query.Set("after", strconv.FormatUint(at.next-1, 10))
	}
	if at.epoch > 0 {
		query.Set("epoch", strconv.FormatUint(at.epoch, 10))
	}
	var found answer
	_, err := r.calls.Call(ctx, "searchEntries", client.Input{Query: query}, &found)
	if err == nil && (found.Epoch == 0 || at.epoch > 0 && found.Epoch != at.epoch) {
		err = fmt.Errorf("K13 answers for epoch %d instead of %d", found.Epoch, at.epoch)
	}
	if err == nil {
		err = found.check(query.Get("type"))
	}
	return found, err
}
