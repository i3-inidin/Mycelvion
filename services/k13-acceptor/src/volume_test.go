// What tests see and do on the volume of the unit.

package main

import (
	"os"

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

// entries returns what is in the log of a unit that has ended, in its last epoch.
func (a *acceptor) entries() []entry.Entry {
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
	size, err := last.Size(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	contents, err := last.Read(a.t.Context(), chain.Section{First: 0, Count: size})
	if err != nil {
		a.t.Fatal(err)
	}
	found := make([]entry.Entry, len(contents))
	for index, content := range contents {
		if found[index], err = entry.Parse(content); err != nil {
			a.t.Fatal(err)
		}
	}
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
