package journal_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

// start returns a stand-in for K13 and how K14 gives it entries.
func start(t *testing.T) (*trusttest.Chain, deliver.Write) {
	t.Helper()
	kernel := trusttest.New(t)
	calls := kernel.Client("k14", evidence.Provider(kernel.Chain.Address), nil)
	return kernel.Chain, journal.At(evidence.NewWriter("k14", calls, servicetest.Catalogue(t, "k14")))
}

// send gives an entry to K13 in the run of its cause.
func send(t *testing.T, write deliver.Write, entry halts.Entry) error {
	t.Helper()
	call := callctx.NewCall(entry.Origin.Purpose)
	call.Run = entry.Origin.Run
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	return write(ctx, []halts.Entry{entry})
}

// K13 takes everything that can happen to halts and to their release. It learns who is behind it, and a
// repeat changes nothing.
func TestEveryChange(t *testing.T) {
	chain, write := start(t)
	entries, _ := haltstest.Life(t)
	for range 2 {
		for _, entry := range entries {
			if err := send(t, write, entry); err != nil {
				t.Errorf("entry %s: %v", entry.Key, err)
			}
		}
	}
	taken := chain.Entries("")
	if len(taken) != len(entries) {
		t.Fatalf("%d entries in the chain, expected %d", len(taken), len(entries))
	}
	var changes []string
	for index, entry := range taken {
		var fields struct {
			Change string `json:"change"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			t.Fatal(err)
		}
		if entry.Principal != entries[index].Principal || entry.Source != "k14" {
			t.Errorf("entry %d of %s names %s", index, entry.Source, entry.Principal)
		}
		changes = append(changes, strings.TrimSpace(entry.Type+" "+fields.Change))
	}
	slices.Sort(changes)
	want := []string{
		"k14.halt active", "k14.halt lapsed", "k14.halt ordered", "k14.halt returned", "k14.journal.gap",
		"k14.release approved", "k14.release ended", "k14.release lapsed", "k14.release observation",
	}
	if changes = slices.Compact(changes); !slices.Equal(changes, want) {
		t.Errorf("changes in the chain %q, expected %q", changes, want)
	}
}

// What K13 does not take is an error, so the entry stays in the journal.
func TestAway(t *testing.T) {
	chain, write := start(t)
	chain.Fail("halted.provider")
	entries, _ := haltstest.Life(t)
	err := send(t, write, entries[0])
	if found, known := problem.As(err); !known || found.Code != "k14.halted.evidence" {
		t.Errorf("without K13: %v", err)
	}
	if taken := chain.Entries(""); len(taken) != 0 {
		t.Errorf("entries %+v", taken)
	}
}
