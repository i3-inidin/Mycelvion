// Entries of the log: adding them in one step and reading them with their leaves.

package tree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/tessera"
	"github.com/transparency-dev/tessera/api"
	"github.com/transparency-dev/tessera/api/layout"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// Append adds entries and returns when they are durable and part of the tree.
func (t *Tree) Append(ctx context.Context, first uint64, contents [][]byte) error {
	return t.alone(ctx, func() error {
		size, err := t.count()
		if err != nil {
			return err
		}
		if size != first {
			return fmt.Errorf("the log has %d entries, not %d: %w", size, first, chain.ErrContradiction)
		}
		return t.add(first, contents)
	})
}

// add gives entries to an appender of their own, which writes them as soon as it has all of them. An
// appender for all rounds would also write when a timer fires. That could split a round, and a timer
// that is held up could let the second part overtake the first.
func (t *Tree) add(first uint64, contents [][]byte) error {
	ctx, stop := context.WithCancel(t.ctx)
	defer stop()
	appender, _, err := t.appender(ctx, tessera.NewAppendOptions().WithCheckpointSigner(unsigned{}).
		WithBatching(uint(len(contents)), never).WithCheckpointInterval(never).
		WithCheckpointRepublishInterval(0).WithGarbageCollectionInterval(0))
	if err != nil {
		return err
	}
	places := make([]tessera.IndexFuture, len(contents))
	for index, content := range contents {
		places[index] = appender.Add(ctx, tessera.NewEntry(content))
	}
	expected := first
	for _, place := range places {
		got, err := place()
		if err != nil {
			return fmt.Errorf("append to the log: %w", err)
		}
		if got.Index != expected {
			return fmt.Errorf("entry %d went to place %d: %w", expected, got.Index, chain.ErrContradiction)
		}
		expected++
	}
	return nil
}

// Read returns entries of the log while it has the given size, each checked against its leaf.
func (t *Tree) Read(ctx context.Context, size uint64, part chain.Section) ([][]byte, error) {
	if part.First+part.Count > size {
		return nil, fmt.Errorf("entries up to %d of a log with %d: %w",
			part.First+part.Count, size, chain.ErrContradiction)
	}
	var contents [][]byte
	err := await(ctx, func() (err error) {
		contents, err = t.read(ctx, size, part)
		return err
	})
	if err != nil {
		return nil, err
	}
	return contents, nil
}

// read reads the bundles that hold a section of the log.
func (t *Tree) read(ctx context.Context, size uint64, part chain.Section) ([][]byte, error) {
	var contents [][]byte
	for each := range layout.Range(part.First, part.Count, size) {
		entries, leaves, err := t.bundle(ctx, each)
		if err != nil {
			return nil, fmt.Errorf("entries from %d on: %w", each.Index*layout.EntryBundleWidth, err)
		}
		for place := each.First; place < each.First+each.N; place++ {
			if !bytes.Equal(rfc6962.DefaultHasher.HashLeaf(entries[place]), leaves[place]) {
				return nil, fmt.Errorf("entry %d does not match its leaf: %w",
					each.Index*layout.EntryBundleWidth+uint64(place), chain.ErrContradiction)
			}
			contents = append(contents, entries[place])
		}
	}
	return contents, nil
}

// bundle reads a bundle of entries and the tile with their leaves. Files that are missing or cannot
// be understood are a contradiction, because the size says that they were written.
func (t *Tree) bundle(ctx context.Context, part layout.RangeInfo) (entries, leaves [][]byte, err error) {
	bundleText, bundleErr := t.files.ReadEntryBundle(ctx, part.Index, part.Partial)
	tileText, tileErr := t.files.ReadTile(ctx, 0, part.Index, part.Partial)
	if err := errors.Join(bundleErr, tileErr); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: %w", chain.ErrContradiction, err)
		}
		return nil, nil, err
	}
	var bundle api.EntryBundle
	var tile api.HashTile
	if err := errors.Join(bundle.UnmarshalText(bundleText), tile.UnmarshalText(tileText)); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", chain.ErrContradiction, err)
	}
	if needed := part.First + part.N; uint(len(bundle.Entries)) < needed || uint(len(tile.Nodes)) < needed {
		return nil, nil, fmt.Errorf("%d entries and %d leaves, expected %d: %w",
			len(bundle.Entries), len(tile.Nodes), needed, chain.ErrContradiction)
	}
	return bundle.Entries, tile.Nodes, nil
}

// unsigned closes the size notes that Tessera keeps beside the log. They are for Tessera alone and
// prove nothing, and their name and their signature say so: checkpoints of K13 come only from
// k13-checkpoint, signed through K18 (K13 LLD 4.1).
type unsigned struct{}

// Name implements note.Signer.
func (unsigned) Name() string { return "mycelvion-size-note-without-signature" }

// KeyHash implements note.Signer.
func (unsigned) KeyHash() uint32 { return 0 }

// Sign implements note.Signer with a checksum that everybody can make.
func (unsigned) Sign(text []byte) ([]byte, error) {
	sum := sha256.Sum256(text)
	return sum[:], nil
}
