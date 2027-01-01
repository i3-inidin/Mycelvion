// What the stand-in for K13 gives back: entries with their leaf, and proofs that a test makes.

package trusttest

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Proof proves that an entry is in the tree of a size, e.g. Inclusion of checkpointtest.Tree.
type Proof func(sequence, size uint64) ([]wire.Hash, error)

// Leaves returns the leaves of all entries in their order, for a test that grows the tree over them.
func (c *Chain) Leaves() []wire.Hash {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.leaves)
}

// Prove lets a test answer for the proofs that entries are in the tree. Without it there are none.
func (c *Chain) Prove(with Proof) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prove = with
}

// keep adds an entry with its time and its leaf: the hash over a zero byte and the canonical form of the
// entry with its personal parts (K13 LLD 2.1, RFC 9162, 2.1.1).
func (c *Chain) keep(entry Entry) error {
	place := len(c.entries)
	c.entries, c.times = append(c.entries, entry), append(c.times, wire.Now())
	form := c.content(place)
	if len(entry.Persons) > 0 {
		form["personal_parts"] = entry.Persons
	}
	text, err := wire.Canonical(form)
	c.leaves = append(c.leaves, wire.SHA256(append([]byte{0}, text...)))
	return err
}

// epoch returns the epoch that a request is about, with its number: the current one, unless the request names
// another. It is nil when there is none with this number. The caller holds the lock.
func (c *Chain) epoch(request *server.Request) (int, *tree) {
	all := append(slices.Clone(c.past), c.tree)
	number := len(all)
	if asked := request.Query.Get("epoch"); asked != "" {
		number, _ = strconv.Atoi(asked)
	}
	if number < 1 || number > len(all) {
		return 0, nil
	}
	return number, &all[number-1]
}

// content returns what an entry says, without its place and its personal parts.
func (t *tree) content(place int) map[string]any {
	entry, previous := t.entries[place], wire.SHA256(nil)
	source := identity.Name{Installation: "test", Component: entry.Source}
	if place > 0 {
		previous = t.leaves[place-1]
	}
	form := map[string]any{
		"type": entry.Type, "version": entry.Version, "time": t.times[place], "source": source.String(),
		"run": entry.Run, "purpose": entry.Purpose, "fields": entry.Fields, "previous": previous,
	}
	for name, value := range map[string]string{
		"area": string(entry.Area), "principal": string(entry.Principal), "actor": string(entry.Actor),
	} {
		if value != "" {
			form[name] = value
		}
	}
	return form
}

// stored returns an entry as K13 gives it to a component.
func (t *tree) stored(epoch, place int) map[string]any {
	form := t.content(place)
	form["epoch"], form["sequence"], form["leaf"] = epoch, place, t.leaves[place]
	return form
}

// getEntry returns an entry that the calling component has written.
func (c *Chain) getEntry(_ context.Context, request *server.Request) (*server.Answer, error) {
	place, err := strconv.Atoi(request.Path["sequence"])
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failure != "" {
		return nil, c.catalogue.New(c.failure)
	}
	number, in := c.epoch(request)
	if err != nil || in == nil || place >= len(in.entries) ||
		component(in.entries[place].Source) != component(request.Call.Caller) {
		return nil, c.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, in.stored(number, place)), nil
}

// Begin says when the chain has begun, for a component under test that has a clock of its own. Without it that is the
// time of the first entry.
func (c *Chain) Begin(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.began = at
}

// getBeginning returns when the first entry of the first epoch was written, if a loss has left it.
func (c *Chain) getBeginning(context.Context, *server.Request) (*server.Answer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failure != "" {
		return nil, c.catalogue.New(c.failure)
	}
	first := append(slices.Clone(c.past), c.tree)[0]
	if len(first.times) == 0 {
		return nil, c.catalogue.New("invalid.not_found")
	}
	began := first.times[0]
	if !c.began.IsZero() {
		began = wire.At(c.began)
	}
	return server.JSON(http.StatusOK, map[string]any{"time": began}), nil
}

// inclusionProof returns the proof that the test makes.
func (c *Chain) inclusionProof(_ context.Context, request *server.Request) (*server.Answer, error) {
	sequence, errSequence := strconv.ParseUint(request.Query.Get("sequence"), 10, 64)
	size, errSize := strconv.ParseUint(request.Query.Get("size"), 10, 64)
	c.mu.Lock()
	failure, prove := c.failure, c.prove
	c.mu.Unlock()
	if failure != "" {
		return nil, c.catalogue.New(failure)
	}
	if prove == nil || errSequence != nil || errSize != nil {
		return nil, c.catalogue.New("invalid.not_found")
	}
	proof, err := prove(sequence, size)
	if err != nil {
		return nil, c.catalogue.New("invalid.not_found", problem.WithCause(err))
	}
	return server.JSON(http.StatusOK, map[string]any{"hashes": proof}), nil
}
