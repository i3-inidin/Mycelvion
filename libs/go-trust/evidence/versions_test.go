// Tests of entries whose type has another version than in this release.

package evidence_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// An entry has waited in a component during its update. K13 gets it as it was made, also when this catalogue does not
// have the type any more, and a repeat is the same entry.
func TestAnEntryThatHasWaitedKeepsItsVersion(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	chain := writer(t, kernel, "k03")
	old := evidence.Entry{Type: "f.access", Version: 7, Key: "one", Fields: map[string]any{"of": "another release"}}
	if _, err := chain.Write(ctx, old); err == nil {
		t.Error("K13 takes a version that it does not know")
	}
	gone := old
	gone.Type, gone.Key = "f.gone", "two"
	for _, each := range []evidence.Entry{old, gone} {
		kernel.Chain.Accept(each.Type, each.Version)
		first, err := chain.Write(ctx, each)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := chain.Write(ctx, each); err != nil || again != first {
			t.Errorf("%s: the repeat is at %+v instead of %+v, %v", each.Type, again, first, err)
		}
		if entry := kernel.Chain.Only(t, each.Type); entry.Version != 7 {
			t.Errorf("%s has version %d", each.Type, entry.Version)
		}
	}
	current := decision("three", "allowed")
	current.Version = 1
	if _, err := chain.Write(ctx, current); err != nil {
		t.Errorf("the version of this catalogue: %v", err)
	}
	current.Fields = map[string]any{"of": "another release"}
	if _, err := chain.Write(ctx, current); err == nil {
		t.Error("the fields of the current version are not checked")
	}
}

// While an installation is updated, a unit of this release meets entries of the next one. The catalogue has their
// version before anybody writes it, so the unit reads on.
func TestAnEntryOfTheNextReleaseIsRead(t *testing.T) {
	today := evidence.Types
	t.Cleanup(func() { evidence.Types = today }) // after the kernel has ended
	kind := `{"type":"f.access","exact":true,"writers":["k03"],"fields":"any","version":`
	evidence.Types = contract.MustLoad([]byte(`{"types":[` + kind + `1}],"next":[` + kind + `2}],
		"schemas":{"$defs":{"any":{"type":"object"}}}}`))
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	reader := evidence.NewReader(kernel.Client("k03", evidence.Provider(kernel.Chain.Address), nil))
	entry := trusttest.Entry{Source: "k03", Purpose: "operations", Run: wire.NewID(), Type: "f.access"}
	entry.Fields = []byte(`{}`)
	for version := 1; version <= 3; version++ {
		entry.Version = version
		kernel.Chain.Forge(t, entry)
		found := 0
		err := reader.Since(ctx, "f.access", time.Unix(0, 0), func(evidence.Stored) error {
			found++
			return nil
		})
		if isKnown := version < 3; isKnown != (err == nil) || isKnown && found != version ||
			!isKnown && !errors.Is(err, evidence.ErrVersion) {
			t.Errorf("version %d: %d entries, %v", version, found, err)
		}
	}
}

// Entries stay when their type changes. A release reads what earlier ones have written. It does not guess what a newer
// one has meant, and nothing is taken then.
func TestAnEntryOfANewerReleaseEndsTheReading(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	calls := kernel.Client("k19", evidence.Provider(kernel.Chain.Address), nil)
	kind, _ := evidence.Types.EvidenceType("h.token.revoked")
	entry := trusttest.Entry{
		Source: "k19", Purpose: "operations", Run: wire.NewID(), Type: kind.Name, Fields: []byte(`{}`),
	}
	var versions []int
	read := func() error {
		versions = nil
		return evidence.NewReader(calls).Since(ctx, kind.Name, time.Unix(0, 0), func(entry evidence.Stored) error {
			versions = append(versions, entry.Version)
			return nil
		})
	}
	for _, version := range []int{kind.Version - 1, kind.Version} {
		entry.Version = version
		kernel.Chain.Forge(t, entry)
	}
	if err := read(); err != nil || !slices.Equal(versions, []int{kind.Version - 1, kind.Version}) {
		t.Errorf("read versions %v, %v", versions, err)
	}
	entry.Version = kind.Version + 1
	kernel.Chain.Forge(t, entry)
	if err := read(); !errors.Is(err, evidence.ErrVersion) || len(versions) != 0 {
		t.Errorf("read versions %v, %v", versions, err)
	}
}
