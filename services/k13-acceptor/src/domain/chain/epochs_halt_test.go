// Epochs that do not fit together, and what is wrong in one that has ended (K13 LLD 3.3 and 6.1).

package chain_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

func TestAnEpochHasToBeginWhereTheOneBeforeEnds(t *testing.T) {
	for name, test := range map[string]struct {
		change says
		// lost says that the epoch before is not there.
		lost bool
	}{
		"another tree is left": {change: func(_ *entry.Entry, fields map[string]any) {
			fields["restored_root"] = wire.SHA256([]byte("another tree"))
		}},
		"more is left than there is": {change: func(_ *entry.Entry, fields map[string]any) {
			fields["restored_size"] = 3
		}},
		"no root": {change: func(_ *entry.Entry, fields map[string]any) { delete(fields, "restored_root") }},
		"it is another epoch": {change: func(_ *entry.Entry, fields map[string]any) {
			fields["epoch"] = 3
		}},
		"it says nothing": {change: func(_ *entry.Entry, fields map[string]any) { clear(fields) }},
		"it says no number": {change: func(_ *entry.Entry, fields map[string]any) {
			fields["restored_size"] = "two"
		}},
		"somebody else has written it": {change: func(first *entry.Entry, _ map[string]any) {
			first.Source = "spiffe://test/k13-checkpoint"
		}},
		"another installation has written it": {change: func(first *entry.Entry, _ map[string]any) {
			first.Source = "spiffe://other/k13"
		}},
		"it is another entry": {change: func(first *entry.Entry, _ map[string]any) {
			first.Type = "f.answer"
		}},
		"the epoch before is missing": {change: truth, lost: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next := over.restored(t, 2, test.change)
				if test.lost {
					clear(next.past)
				}
				running, stop := start(t, next)
				defer stop()
				time.Sleep(time.Minute)
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("reason %s", reason)
				}
				if len(next.calls) != 0 {
					t.Errorf("%v, although nobody knows what is left", next.calls)
				}
				if _, err := running.Entry(t.Context(), 2, 0); reasonOf(t, err) != chain.Consistency {
					t.Errorf("a reader got %v", err)
				}
			})
		})
	}
}

// What has ended is guarded as well: nobody writes there, so nobody else would notice.
func TestAChangeInAnEpochThatHasEndedHaltsTheChain(t *testing.T) {
	for name, change := range map[string]func(*state){
		"an entry":           func(s *state) { s.changed[0] = true },
		"a row of the index": func(s *state) { s.leaves[0] = entry.Empty },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next, leaves := over.restored(t, 2, truth), slices.Clone(over.leaves)
				running, stop := guard(t, next)
				time.Sleep(time.Minute)
				if err := running.Ready(); err != nil {
					t.Fatalf("nothing was changed: %v", err)
				}
				over.set(func() { change(over) })
				time.Sleep(2 * time.Hour)
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("reason %s", reason)
				}
				stop()
				if next.suspect == nil || next.suspect.Epoch != 1 {
					t.Errorf("remembered %+v", next.suspect)
				}
				running, stop = guard(t, next)
				defer stop()
				if reason := halted(t, running); reason != chain.Consistency {
					t.Errorf("reason %s after a restart", reason)
				}
				over.set(func() { over.leaves = leaves; clear(over.changed) })
				time.Sleep(2 * time.Second)
				write(t, running, drafts("new")...)
			})
		})
	}
}

// Something can be wrong with entries that a restore loses afterwards. Then the first entry of the next epoch says
// that they are gone, and there is nothing left to repair.
func TestWhatWasWrongWithLostEntriesIsOver(t *testing.T) {
	for name, test := range map[string]struct {
		at     chain.Spot
		reason chain.Reason
	}{
		"an entry":                 {chain.Spot{Epoch: 1, Kind: "entries", First: 2, Second: 1}, ""},
		"entries up to a lost one": {chain.Spot{Epoch: 1, Kind: "entries", First: 1, Second: 2}, ""},
		"a root":                   {chain.Spot{Epoch: 1, Kind: "root", First: 3}, ""},
		"a proof of an entry":      {chain.Spot{Epoch: 1, Kind: "inclusion", Second: 3}, ""},
		"a proof of growth":        {chain.Spot{Epoch: 1, Kind: "consistency", First: 1, Second: 3}, ""},
		"an epoch that is not there": {
			chain.Spot{Epoch: 7, Kind: "entries", Second: 1}, chain.Consistency,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next := over.restored(t, 2, truth)
				next.suspect = &test.at
				running, stop := start(t, next)
				defer stop()
				if test.reason != "" {
					if reason := halted(t, running); reason != test.reason {
						t.Errorf("reason %s", reason)
					}
					return
				}
				write(t, running, drafts("new")...)
				next.set(func() {
					if next.suspect != nil {
						t.Errorf("%+v is still remembered", *next.suspect)
					}
				})
			})
		})
	}
}

// Until k13-checkpoint has signed the change, the last checkpoint is one of the epoch before.
func TestTheLastCheckpointCanBeOneOfTheEpochBefore(t *testing.T) {
	other := wire.SHA256([]byte("another tree"))
	for name, test := range map[string]struct {
		last   func(left, now [][]byte) chain.Signed
		reason chain.Reason
	}{
		"over a lost entry": {func(_, _ [][]byte) chain.Signed {
			return chain.Signed{Epoch: 1, Size: 3, Root: other}
		}, ""},
		"over what is left": {func(left, _ [][]byte) chain.Signed { return treeOf(left) }, ""},
		"over less":         {func(left, _ [][]byte) chain.Signed { return treeOf(left[:1]) }, ""},
		"over this epoch": {func(_, now [][]byte) chain.Signed {
			return chain.Signed{Epoch: 2, Size: 1, Root: rootOf(now)}
		}, ""},
		"over more than was lost": {func(_, _ [][]byte) chain.Signed {
			return chain.Signed{Epoch: 1, Size: 4, Root: other}
		}, chain.Consistency},
		"over another tree": {func(_, _ [][]byte) chain.Signed {
			return chain.Signed{Epoch: 1, Size: 2, Root: other}
		}, chain.Consistency},
		"over more than this epoch has": {func(_, _ [][]byte) chain.Signed {
			return chain.Signed{Epoch: 2, Size: 2, Root: other}
		}, chain.Consistency},
		"over a later epoch": {func(_, now [][]byte) chain.Signed {
			return chain.Signed{Epoch: 3, Size: 1, Root: rootOf(now)}
		}, chain.Consistency},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next := over.restored(t, 2, truth)
				next.answers(test.last(over.log, next.log), nil)
				running, stop := start(t, next)
				defer stop()
				if test.reason == "" {
					write(t, running, drafts("new")...)
					return
				}
				if reason := halted(t, running); reason != test.reason {
					t.Errorf("reason %s", reason)
				}
			})
		})
	}
}
