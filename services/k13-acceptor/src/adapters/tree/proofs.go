// Reading a log: roots and proofs, made from the tiles (RFC 9162, 2.1). Everything is compared with the root of
// the tree as it was last seen, so what was changed on the volume since then is found when it is needed.

package tree

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"github.com/transparency-dev/merkle/compact"
	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/tessera/api/layout"
	"github.com/transparency-dev/tessera/client"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// Log is the log of an epoch for reading.
type Log struct {
	files client.FileFetcher

	mu sync.RWMutex
	// known is the tree as it was last seen; its root is nil before the first time. In an epoch that has ended
	// it is the tree that is left.
	known state
}

// seen returns the tree as it was last seen.
func (l *Log) seen() state {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.known
}

// Root returns the root the tree had when it was as large as given.
func (l *Log) Root(ctx context.Context, of uint64) (wire.Hash, error) {
	var root []byte
	err := l.look(ctx, func(ctx context.Context, all *view) error {
		past, err := all.past(ctx, of)
		root = past.root
		return err
	})
	if err != nil {
		return "", fmt.Errorf("root of %d entries: %w", of, err)
	}
	return entry.Hash(root), nil
}

// Inclusion returns the proof that an entry is in the tree of a size it had.
func (l *Log) Inclusion(ctx context.Context, sequence, of uint64) ([]wire.Hash, error) {
	var found [][]byte
	err := l.look(ctx, func(ctx context.Context, all *view) error {
		past, err := all.past(ctx, of)
		if err != nil {
			return err
		}
		found, err = all.inclusion(ctx, sequence, past)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("proof of entry %d in %d: %w", sequence, of, err)
	}
	return hashes(found), nil
}

// Consistency returns the proof that the tree of one size it had contains that of a smaller one.
func (l *Log) Consistency(ctx context.Context, from, to uint64) ([]wire.Hash, error) {
	var found [][]byte
	err := l.look(ctx, func(ctx context.Context, all *view) error {
		before, err := all.past(ctx, from)
		if err != nil {
			return err
		}
		after, err := all.past(ctx, to)
		if err != nil {
			return err
		}
		found, err = all.growth(ctx, before, after)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("proof from %d to %d entries: %w", from, to, err)
	}
	return hashes(found), nil
}

// hashes returns the hashes of a proof in the form of the contracts.
func hashes(raw [][]byte) []wire.Hash {
	made := make([]wire.Hash, len(raw))
	for index, each := range raw {
		made[index] = entry.Hash(each)
	}
	return made
}

// look answers a question about the tree as it was last seen.
func (l *Log) look(ctx context.Context, question func(ctx context.Context, all *view) error) error {
	return await(ctx, func() error { return l.ask(ctx, l.seen(), question) })
}

// ask answers a question about a state of the tree.
func (l *Log) ask(ctx context.Context, now state, question func(ctx context.Context, all *view) error) error {
	all := &view{files: l.files, now: now, tiles: map[[2]uint64][]byte{}}
	err := question(ctx, all)
	if all.fault != nil {
		return all.fault
	}
	if err != nil {
		// Every file could be read, so what they say does not fit together.
		return fmt.Errorf("%w: %w", chain.ErrContradiction, err)
	}
	return nil
}

// state is a tree by its size and its root.
type state struct {
	size uint64
	root []byte
}

// view reads the files of the tree for one question.
type view struct {
	files client.FileFetcher
	now   state
	// tiles are those read before, by level and index.
	tiles map[[2]uint64][]byte
	// fault is the first error of a file, because Tessera passes on only its text.
	fault error
}

// fetch implements client.TileFetcherFunc. It reads the tiles of the tree as it is now, also for
// questions about a smaller one: they have all hashes of the smaller tree, while a tile of just its
// size may never have been written.
func (v *view) fetch(ctx context.Context, level, index uint64, _ uint8) ([]byte, error) {
	place := [2]uint64{level, index}
	if text, known := v.tiles[place]; known {
		return text, nil
	}
	text, err := v.files.ReadTile(ctx, level, index, layout.PartialTileSize(level, index, v.now.size))
	if err != nil {
		return nil, v.failed(err)
	}
	v.tiles[place] = text
	return text, nil
}

// failed keeps the error of a file. A file that is missing is a contradiction, because the size says
// that it was written.
func (v *view) failed(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("%w: %w", chain.ErrContradiction, err)
	}
	if v.fault == nil {
		v.fault = err
	}
	return err
}

// root returns the root of the first entries, up to a number.
func (v *view) root(ctx context.Context, count uint64) ([]byte, error) {
	if count == 0 {
		return rfc6962.DefaultHasher.EmptyRoot(), nil
	}
	nodes, err := client.FetchRangeNodes(ctx, count, v.fetch)
	if err != nil {
		return nil, err
	}
	factory := compact.RangeFactory{Hash: rfc6962.DefaultHasher.HashChildren}
	covered, err := factory.NewRange(0, count, nodes)
	if err != nil {
		return nil, err
	}
	return covered.GetRootHash(nil)
}

// past returns the tree as it was with a number of entries, and proves that it has become what it is
// now by adding entries only.
func (v *view) past(ctx context.Context, count uint64) (state, error) {
	root, err := v.root(ctx, count)
	if err != nil {
		return state{}, err
	}
	was := state{count, root}
	_, err = v.growth(ctx, was, v.now)
	return was, err
}

// growth returns the proof that a tree contains an earlier one.
func (v *view) growth(ctx context.Context, from, to state) ([][]byte, error) {
	builder, err := client.NewProofBuilder(ctx, to.size, v.fetch)
	if err != nil {
		return nil, err
	}
	found, err := builder.ConsistencyProof(ctx, from.size, to.size)
	if err != nil {
		return nil, err
	}
	return found, proof.VerifyConsistency(rfc6962.DefaultHasher, from.size, to.size, found, from.root, to.root)
}

// inclusion returns the proof that an entry is in a tree. The hashes in it that come from the tile of
// the entry are computed from all leaves of that tile, so the proof holds only if none was changed.
func (v *view) inclusion(ctx context.Context, sequence uint64, in state) ([][]byte, error) {
	leaves, err := client.FetchLeafHashes(ctx, v.fetch, sequence, 1, in.size)
	if err != nil {
		return nil, err
	}
	builder, err := client.NewProofBuilder(ctx, in.size, v.fetch)
	if err != nil {
		return nil, err
	}
	found, err := builder.InclusionProof(ctx, sequence)
	if err != nil {
		return nil, err
	}
	return found, proof.VerifyInclusion(rfc6962.DefaultHasher, sequence, in.size, leaves[0], found, in.root)
}
