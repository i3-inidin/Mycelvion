// The files of raft on the volume of a node, as something that can fail. Raft waits without an end for a
// volume that hangs, while the heartbeats of a leader go on and keep the others from electing another one.
// And it ends the whole process when it cannot write down a new term. A node must do neither: it counts as
// lost as long as its volume takes nothing, and says so (K14 LLD 3.8).

package replica

import (
	"fmt"
	"sync"
	"time"

	"github.com/hashicorp/raft"
)

const (
	// stuckTime is how long the volume may take nothing before the node counts as lost. No caller waits
	// longer for a command.
	stuckTime = leaderTime
	// stuckPause is the time between two attempts to write what raft cannot go on without.
	stuckPause = time.Second
)

// store is what raft keeps in files.
type store interface {
	raft.LogStore
	raft.StableStore
	Close() error
}

// volume is a store that knows whether it takes what raft writes.
type volume struct {
	store

	mu sync.Mutex
	// waiting is the number of changes that have not ended yet. moved is when the last one has ended or,
	// if none was waiting, when the first of them has begun.
	waiting int
	moved   time.Time
	// failure is why the last change has failed.
	failure error
}

// stuck returns an error as long as the node counts as lost: a change waits, and the volume has taken
// nothing for too long.
func (v *volume) stuck() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	since := time.Since(v.moved)
	if v.waiting == 0 || since < stuckTime {
		return nil
	}
	err := fmt.Errorf("the volume of this node has taken nothing for %s", since.Round(time.Second))
	if v.failure != nil {
		err = fmt.Errorf("%w: %w", err, v.failure)
	}
	return err
}

// trouble returns what can keep the book of this node behind the others: the volume is stuck, or it has
// refused the last change. The next change may succeed, so nothing depends on this but what people read.
func (v *volume) trouble() error {
	if err := v.stuck(); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.failure == nil {
		return nil
	}
	return fmt.Errorf("the volume of this node has refused the last change: %w", v.failure)
}

// change carries out a change of the files.
func (v *volume) change(carryOut func() error) error {
	v.mu.Lock()
	if v.waiting++; v.waiting == 1 {
		v.moved = time.Now()
	}
	v.mu.Unlock()
	err := carryOut()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.waiting--
	v.moved, v.failure = time.Now(), err
	return err
}

// StoreLog implements raft.LogStore.
func (v *volume) StoreLog(entry *raft.Log) error {
	return v.StoreLogs([]*raft.Log{entry})
}

// StoreLogs implements raft.LogStore.
func (v *volume) StoreLogs(entries []*raft.Log) error {
	return v.change(func() error { return v.store.StoreLogs(entries) })
}

// DeleteRange implements raft.LogStore.
func (v *volume) DeleteRange(first, last uint64) error {
	return v.change(func() error { return v.store.DeleteRange(first, last) })
}

// Set implements raft.StableStore.
func (v *volume) Set(key, value []byte) error {
	return v.change(func() error { return v.store.Set(key, value) })
}

// SetUint64 implements raft.StableStore. It returns only when the number is written, because raft ends
// the process otherwise. Until then the node takes no part in anything, and the others go on without it.
func (v *volume) SetUint64(key []byte, value uint64) error {
	return v.change(func() error {
		for {
			err := v.store.SetUint64(key, value)
			if err == nil {
				return nil
			}
			v.mu.Lock()
			v.failure = err
			v.mu.Unlock()
			time.Sleep(stuckPause)
		}
	})
}
