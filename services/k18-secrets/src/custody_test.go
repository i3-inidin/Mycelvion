// Tests of the unit as its holders see it (K18 LLD part 3, 3 and 4.3).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const unknown = "k18.invalid.not_found"

func TestAHolderGetsEachNewValue(t *testing.T) {
	stage := start(t)
	stage.put(models, "first", nil)
	expected := secrets.Value{Ref: "secret/k10-adapter/models@1", Kind: "other", Value: "first", CacheTime: 3600}
	if value, code := stage.read(holder, models, 0); code != "" || value != expected {
		t.Errorf("the holder gets %+v, %s", value, code)
	}

	made := stage.put(models, "second", map[string]any{"kind": "password", "overlap_s": 600})
	news := stage.hear("created 1", "rotated 2")
	if news[1].Secret != models || news[1].PreviousReadableUntil != made.Versions[1].ReadableUntil {
		t.Errorf("the holder hears %+v of %+v", news[1], made)
	}
	before, _ := stage.read(holder, models, 1)
	if before.Value != "first" || before.CacheTime > 600 {
		t.Errorf("the version before: %+v", before)
	}
	if value, _ := stage.read(holder, models, 0); value.Value != "second" || value.Kind != "password" {
		t.Errorf("the new version: %+v", value)
	}

	stage.put(models, "third", map[string]any{"overlap_s": 0})
	if value, code := stage.read(holder, models, 2); code != unknown {
		t.Errorf("after the overlap: %+v, %s", value, code)
	}
	stage.eventually("the end of the overlap in the evidence chain", func() bool {
		entries := stage.entries()
		last := entries[len(entries)-1]
		return last.Change == secrets.OverlapEnd && last.Version == 2
	})
	stage.hear("created 1", "rotated 2", "rotated 3")
}

func TestNobodyElseGetsAValue(t *testing.T) {
	const stranger = "k09-connector-files"
	stage := start(t)
	stage.put(models, "first", nil)
	other := secrets.Secret{Owner: holder, Name: "another"}
	for _, secret := range []secrets.Secret{models, other} {
		if value, code := stage.read(stranger, secret, 0); code != unknown {
			t.Errorf("a stranger asks for %s: %+v, %s", secret.ID(), value, code)
		}
	}
	if value, code := stage.read(holder, other, 0); code != unknown {
		t.Errorf("the holder asks for what does not exist: %+v, %s", value, code)
	}
	entries := stage.entries()
	if len(entries) != 3 {
		t.Fatalf("%d entries: %+v", len(entries), entries)
	}
	for index, name := range []string{"models", "another"} {
		refused := entries[index+1]
		if refused.Name != name || refused.Refusal != secrets.NotOwner || refused.Reader != stranger {
			t.Errorf("entry %+v", refused)
		}
	}
}

// write puts an entry into the evidence chain that the unit knows nothing about, as if its confirmation
// had got lost.
func (s *stage) write(entry secrets.Entry) {
	s.t.Helper()
	calls := s.Client("k18-secrets", evidence.Provider(s.Chain.Address), nil)
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("operations"))
	defer end()
	_, err := evidence.NewWriter("k18-secrets", calls, api.Catalogue).
		Write(ctx, evidence.Entry{Type: "k18.secret", Fields: entry})
	if err != nil {
		s.t.Fatal(err)
	}
}

func TestWhatTheChainCallsDestroyedIsDestroyed(t *testing.T) {
	stage := start(t)
	stage.put(models, "first", nil)
	stage.put(models, "second", nil)
	stage.write(secrets.Entry{
		Secret: models, Version: 2, Change: secrets.Destruction, ReasonHash: wire.SHA256([]byte(because)),
	})
	stage.hear("created 1", "rotated 2", "destroyed 2")
	if value, code := stage.read(holder, models, 0); code != unknown {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
	stage.run()
	if value, code := stage.read(holder, models, 1); code != "" || value.Value != "first" {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
	if value, code := stage.read(holder, models, 2); code != unknown {
		t.Errorf("after another start the holder gets %+v, %s", value, code)
	}
}

// Numbers begin again in a new epoch of the evidence chain, so the entry has a lower one than the version.
func TestADestructionAfterALossOfTheChainCounts(t *testing.T) {
	stage := start(t)
	stage.put(models, "first", nil)
	stage.put(models, "second", nil)
	stage.Chain.Lose(len(stage.Chain.Entries("")))
	stage.write(secrets.Entry{
		Secret: models, Version: 2, Change: secrets.Destruction, ReasonHash: wire.SHA256([]byte(because)),
	})
	stage.hear("created 1", "rotated 2", "destroyed 2")
	if value, code := stage.read(holder, models, 2); code != unknown {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
}

// The chain has taken the entry, K18 has not stored the destruction, and then the chain has lost entries.
func TestADestructionBeforeALossOfTheChainCounts(t *testing.T) {
	stage := start(t)
	stage.put(models, "first", nil)
	if err := stage.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	stage.unit = nil
	stage.write(secrets.Entry{
		Secret: models, Version: 1, Change: secrets.Destruction, ReasonHash: wire.SHA256([]byte(because)),
	})
	stage.Chain.Lose(len(stage.Chain.Entries("")))
	stage.run()
	if value, code := stage.read(holder, models, 0); code != unknown {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
}

// The entry has the number of one that is stored already.
func TestAfterALossOfTheChainANewValueCanBeStored(t *testing.T) {
	stage := start(t)
	stage.put(models, "first", nil)
	stage.Chain.Lose(len(stage.Chain.Entries("")))
	stage.put(models, "second", nil)
	stage.hear("created 1", "rotated 2")
	if value, code := stage.read(holder, models, 0); code != "" || value.Value != "second" {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
}

func TestWithoutTheChainNobodyGetsAValue(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Chain.Fail("halted.provider")
	stage := &stage{Kernel: kernel, t: t}
	stage.unit = kernel.Start(component(), settingsOf(t, kernel.Installation))
	if _, code := stage.read(holder, models, 0); code != "k18.halted.provider" {
		t.Errorf("before the first comparison: %q", code)
	}
	if report := stage.unit.Report(); report.Ready {
		t.Error("the unit is ready although it does not know what is destroyed")
	}
	kernel.Chain.Fail("")
	stage.unit.Address()
	if _, code := stage.read(holder, models, 0); code != unknown {
		t.Errorf("after the first comparison: %q", code)
	}
}
