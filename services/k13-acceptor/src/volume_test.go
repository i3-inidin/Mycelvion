// What tests see and do on the volume of the unit.

package main

import (
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree/treetest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// volume returns the directory of the log.
func (a *acceptor) volume() *os.Root {
	a.t.Helper()
	root, err := os.OpenRoot(a.settings["LOG_DIR"])
	if err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() { _ = root.Close() })
	return root
}

// inside lets work look into the volume of a unit that has ended. It gets the log of the last epoch and the
// number of its entries.
func (a *acceptor) inside(work func(volume *tree.Volume, last *tree.Tree, size uint64) error) {
	a.t.Helper()
	volume, err := tree.Mount(a.settings["LOG_DIR"])
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = volume.Close() }()
	last, err := volume.Latest(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	defer last.Close()
	size, err := last.Size(a.t.Context())
	if err == nil {
		err = work(volume, last, size)
	}
	if err != nil {
		a.t.Fatal(err)
	}
}

// entries returns what is in the log of a unit that has ended, in its last epoch.
func (a *acceptor) entries() []entry.Entry {
	a.t.Helper()
	var found []entry.Entry
	a.inside(func(_ *tree.Volume, last *tree.Tree, size uint64) error {
		contents, err := last.Read(a.t.Context(), chain.Section{First: 0, Count: size})
		if err != nil {
			return err
		}
		for _, content := range contents {
			stored, err := entry.Parse(content)
			if err != nil {
				return err
			}
			found = append(found, stored)
		}
		return nil
	})
	return found
}

// backup returns a copy of the volume of a unit that has ended.
func (a *acceptor) backup() string {
	a.t.Helper()
	copied := treetest.Volume(a.t)
	if err := os.CopyFS(copied, os.DirFS(a.settings["LOG_DIR"])); err != nil {
		a.t.Fatal(err)
	}
	return copied
}

// begin begins the next epoch in the volume of a unit that has ended. Its first entry says which the last entry
// is that was lost. It returns the tree that is left.
func (a *acceptor) begin(lost uint64) (left chain.Signed) {
	a.t.Helper()
	a.inside(func(volume *tree.Volume, last *tree.Tree, size uint64) error {
		root, err := last.Root(a.t.Context(), size)
		if err != nil {
			return err
		}
		left = chain.Signed{Epoch: last.Epoch(), Size: size, Root: root}
		fields, err := wire.Canonical(map[string]any{
			"epoch": left.Epoch + 1, "reason": "storage_loss", "lost_from": size, "lost_to": lost,
			"restored_size": size, "restored_root": root,
		})
		if err != nil {
			return err
		}
		content, err := entry.Entry{
			Type: chain.Beginning, Version: 3, Time: wire.Now(), Source: "spiffe://test/k13", Run: wire.NewID(),
			Purpose: "system.checkpoint", Fields: fields, Previous: entry.Empty,
		}.Canonical()
		if err != nil {
			return err
		}
		next, err := volume.Open(left.Epoch + 1)
		if err != nil {
			return err
		}
		defer next.Close()
		return next.Append(a.t.Context(), 0, [][]byte{content})
	})
	return left
}
