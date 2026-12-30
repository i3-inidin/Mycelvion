// Entries of the log: adding them in one step, and reading them after a comparison with the tree.

package tree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/tessera"
	"github.com/transparency-dev/tessera/api"
	"github.com/transparency-dev/tessera/api/layout"
	"github.com/transparency-dev/tessera/client"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// Append adds entries and returns when they are durable and part of a tree that contains the one
// before.
func (t *Tree) Append(ctx context.Context, first uint64, contents [][]byte) error {
	return t.alone(ctx, func() error {
		size, err := t.size(t.ctx)
		if err != nil {
			return fmt.Errorf("read the size of the log: %w", err)
		}
		if size != first {
			return fmt.Errorf("the log has %d entries, not %d: %w", size, first, chain.ErrContradiction)
		}
		if err := t.add(first, contents); err != nil {
			return err
		}
		_, err = t.count()
		return err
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

// Read returns entries of the log, each checked against the root of the tree.
func (t *Tree) Read(ctx context.Context, part chain.Section) ([][]byte, error) {
	var contents [][]byte
	err := t.look(ctx, func(ctx context.Context, all *view) error {
		if all.now.size < part.First+part.Count {
			return fmt.Errorf("the log has %d", all.now.size)
		}
		for bundle := range layout.Range(part.First, part.Count, all.now.size) {
			entries, err := all.entries(ctx, bundle)
			if err != nil {
				return err
			}
			contents = append(contents, entries...)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%d entries from %d on: %w", part.Count, part.First, err)
	}
	return contents, nil
}

// entries returns the entries of one bundle after comparing them with their leaves, and the leaves
// with the root.
func (v *view) entries(ctx context.Context, part layout.RangeInfo) ([][]byte, error) {
	text, err := v.files.ReadEntryBundle(ctx, part.Index, part.Partial)
	if err != nil {
		return nil, v.failed(err)
	}
	var bundle api.EntryBundle
	if err := bundle.UnmarshalText(text); err != nil {
		return nil, err
	}
	first, end := part.Index*layout.EntryBundleWidth+uint64(part.First), part.First+part.N
	if uint(len(bundle.Entries)) < end {
		return nil, fmt.Errorf("a bundle has %d entries, expected %d", len(bundle.Entries), end)
	}
	leaves, err := client.FetchLeafHashes(ctx, v.fetch, first, uint64(part.N), v.now.size)
	if err != nil {
		return nil, err
	}
	entries, sequence := bundle.Entries[part.First:end], first
	for index, content := range entries {
		if !bytes.Equal(rfc6962.DefaultHasher.HashLeaf(content), leaves[index]) {
			return nil, fmt.Errorf("entry %d does not match its leaf", sequence)
		}
		sequence++
	}
	_, err = v.inclusion(ctx, first, v.now)
	return entries, err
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
