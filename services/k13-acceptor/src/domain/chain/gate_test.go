// Who writes before two people have confirmed a new epoch, and what confirms it (K13 LLD 6.1).

package chain_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

// by returns an entry of a component.
func by(component, key string) intake.Draft {
	made := draft(key, "a")
	made.Component, made.Entry.Source = component, "spiffe://test/"+component
	return made
}

// released returns the entry of K14 that two people have released a halt of the installation, or what the changes
// make of it.
func released(t *testing.T, key string, changes map[string]any) intake.Draft {
	t.Helper()
	fields := map[string]any{
		"halt": "0193c1a2-0000-7000-8000-000000000002", "change": "observation", "second_person": true,
		"at": wire.Now(),
	}
	maps.Copy(fields, changes)
	said, err := wire.Canonical(fields)
	if err != nil {
		t.Fatal(err)
	}
	made := by("k14", key)
	made.Entry.Type, made.Entry.Version, made.Entry.Fields = "k14.release", 2, said
	return made
}

// waits checks whether a chain waits for the confirmation of its epoch: then it takes nothing from K05, and K14
// hears why.
func waits(t *testing.T, running *chain.Chain, key string, expected bool) {
	t.Helper()
	_, err := running.Write(t.Context(), []intake.Draft{by("k05", key)})
	halt, _ := running.Halted()
	if !expected {
		if err != nil || halt != nil || running.Confirmed() != nil {
			t.Errorf("%v, halt %v, although two people have confirmed the epoch", err, halt)
		}
		return
	}
	if reasonOf(t, err) != chain.Unconfirmed || halt == nil || halt.Reason != chain.Unconfirmed ||
		running.Confirmed() == nil {
		t.Errorf("%v, halt %v, although nobody has confirmed the epoch", err, halt)
	}
}

func TestWhoWritesBeforeAnEpochIsConfirmed(t *testing.T) {
	needed := []string{"k01", "k02", "k03", "k13", "k14", "k18", "k19", "k22"}
	synctest.Test(t, func(t *testing.T) {
		over, _ := three(t)
		running, stop := start(t, over.restored(t, 2, truth))
		defer stop()
		for number := range 22 {
			component := fmt.Sprintf("k%02d", number+1)
			_, err := running.Write(t.Context(), []intake.Draft{by(component, "a")})
			if slices.Contains(needed, component) != (err == nil) {
				t.Errorf("%s: %v", component, err)
			}
			if err != nil && reasonOf(t, err) != chain.Unconfirmed {
				t.Errorf("%s: %v", component, err)
			}
		}
		if size := running.Head().Size; size != 1+uint64(len(needed)) || running.Ready() != nil {
			t.Errorf("%d entries, %v", size, running.Ready())
		}
		batch := []intake.Draft{by("k02", "b"), by("k05", "b")}
		if _, err := running.Write(t.Context(), batch); reasonOf(t, err) != chain.Unconfirmed {
			t.Errorf("a batch with an entry of K05: %v", err)
		}
		if _, err := running.Tree(t.Context()); err != nil {
			t.Errorf("readers and the signer go on: %v", err)
		}
	})
}

func TestTwoPeopleConfirmAnEpoch(t *testing.T) {
	for name, test := range map[string]struct {
		changes  map[string]any
		confirms bool
	}{
		"two have released a halt":   {nil, true},
		"one has released a halt":    {map[string]any{"second_person": false}, false},
		"a halt has ended by itself": {map[string]any{"second_person": false, "automatic": true}, false},
		"the first one has agreed":   {map[string]any{"change": "approved", "second_person": false}, false},
		"the observation is over":    {map[string]any{"change": "ended"}, false},
		"it was before the epoch": {
			map[string]any{"at": wire.At(time.Date(1999, 12, 31, 23, 59, 59, 0, time.UTC))}, false,
		},
		"it was at some time": {map[string]any{"at": "yesterday"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next := over.restored(t, 2, truth)
				running, stop := start(t, next)
				time.Sleep(time.Second)
				waits(t, running, "a", true)
				for number := range 120 { // so many that a restart does not find them in one search
					write(t, running, released(t, fmt.Sprint(number), map[string]any{"change": "approved"}))
				}
				write(t, running, released(t, "last", test.changes))
				waits(t, running, "b", !test.confirms)
				stop()
				running, stop = start(t, next)
				defer stop()
				waits(t, running, "c", !test.confirms)
			})
		})
	}
}

// Another component cannot confirm the epoch with the words of K14.
func TestOnlyTheTypeOfK14ConfirmsAnEpoch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, _ := three(t)
		running, stop := start(t, over.restored(t, 2, truth))
		defer stop()
		time.Sleep(time.Second)
		other := released(t, "a", nil)
		other.Entry.Type = "system.boot"
		write(t, running, other)
		waits(t, running, "a", true)
	})
}

// Neither can another unit of K14, or the K14 of another installation, although the entry is of that type. A start
// that reads the entry in the log sees that, too.
func TestNobodyElseConfirmsAnEpochForK14(t *testing.T) {
	for _, source := range []string{"spiffe://test/k14-console", "spiffe://other/k14"} {
		t.Run(source, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next := over.restored(t, 2, truth)
				running, stop := start(t, next)
				time.Sleep(time.Second)
				foreign := released(t, "a", nil)
				foreign.Entry.Source = source
				write(t, running, foreign)
				waits(t, running, "a", true)
				names(t, running, source)
				stop()
				running, stop = start(t, next)
				defer stop()
				waits(t, running, "b", true)
				names(t, running, source)
				time.Sleep(time.Second)
				write(t, running, released(t, "b", nil))
				waits(t, running, "c", false)
			})
		})
	}
}

// names checks whether the health report of a chain that waits says who has written a release that does not count.
func names(t *testing.T, running *chain.Chain, source string) {
	t.Helper()
	if notice := running.Confirmed(); notice == nil || !strings.Contains(notice.Error(), source) {
		t.Errorf("an administrator reads %v, which does not name %s", notice, source)
	}
}

// Whoever releases the halt reads which checkpoint K18 does not confirm, also after another start. One that it does
// confirm is not worth a word.
func TestTheTwoPeopleReadOfACheckpointWithoutARecord(t *testing.T) {
	const doubt = "K18 has no record of the checkpoint of 3 entries of epoch 1"
	for _, isConfirmed := range []bool{true, false} {
		t.Run(fmt.Sprint(isConfirmed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over, _ := three(t)
				next := over.restored(t, 2, truth)
				running, stop := start(t, next)
				time.Sleep(time.Second)
				write(t, running, goneOn(t, chain.Signed{Epoch: 1, Size: 3, Root: wire.SHA256(nil)}, isConfirmed))
				for range 2 {
					waits(t, running, "a", true)
					if text := running.Confirmed().Error(); strings.Contains(text, doubt) == isConfirmed {
						t.Errorf("an administrator reads %s", text)
					}
					stop()
					running, stop = start(t, next)
				}
				defer stop()
				write(t, running, released(t, "b", nil))
				waits(t, running, "b", false)
			})
		})
	}
}

// goneOn returns the entry about a checkpoint by a locked key from which the signing has gone on.
func goneOn(t *testing.T, from chain.Signed, isConfirmed bool) intake.Draft {
	t.Helper()
	said, err := wire.Canonical(map[string]any{
		"epoch": from.Epoch, "size": from.Size, "root": from.Root, "confirmed": isConfirmed,
	})
	if err != nil {
		t.Fatal(err)
	}
	made := by("k13", "change")
	made.Entry.Type, made.Entry.Fields = "system.checkpoint_key", said
	made.Entry.Source = "spiffe://test/k13-checkpoint"
	return made
}

// The confirmation of one epoch says nothing about the next one.
func TestEveryEpochIsConfirmedAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, _ := three(t)
		second := over.restored(t, 2, truth)
		running, stop := start(t, second)
		time.Sleep(time.Second)
		write(t, running, released(t, "a", nil))
		waits(t, running, "a", false)
		stop()
		running, stop = start(t, second.restored(t, 2, truth))
		defer stop()
		time.Sleep(time.Second)
		waits(t, running, "b", true)
		write(t, running, released(t, "b", nil))
		waits(t, running, "b", false)
	})
}

// A failure while the epoch waits does not open it, and none after the confirmation closes it.
func TestAFailureDoesNotMoveTheGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over, _ := three(t)
		next := over.restored(t, 2, truth)
		running, stop := start(t, next)
		defer stop()
		for _, closed := range []bool{true, false} {
			if !closed {
				write(t, running, released(t, "a", nil))
			}
			next.set(func() { next.chance = 1 })
			time.Sleep(6 * time.Second)
			if reason := halted(t, running); reason != chain.Log {
				t.Errorf("reason %s", reason)
			}
			next.set(func() { next.chance = 0 })
			time.Sleep(2 * time.Second)
			waits(t, running, fmt.Sprint(closed), closed)
		}
	})
}
