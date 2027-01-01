package replica

import (
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/raft"
)

// weary stands between raft and the files of a node. It lets the volume hang, or refuse every change.
type weary struct {
	store

	mu      sync.Mutex
	hangs   bool
	refusal error
	// well is closed while the volume does not hang.
	well chan struct{}
}

// newWeary returns the files of a node with a volume that is well.
func newWeary(files store) *weary {
	well := make(chan struct{})
	close(well)
	return &weary{store: files, well: well}
}

// hang lets every change wait.
func (w *weary) hang() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hangs, w.well = true, make(chan struct{})
}

// fill lets the volume refuse every change.
func (w *weary) fill() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refusal = errors.New("no space left on device")
}

// heal ends whatever is wrong with the volume.
func (w *weary) heal() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hangs {
		close(w.well)
	}
	w.hangs, w.refusal = false, nil
}

// take returns whether the volume takes a change now, as soon as it does not hang.
func (w *weary) take() error {
	w.mu.Lock()
	well, refusal := w.well, w.refusal
	w.mu.Unlock()
	<-well
	return refusal
}

func (w *weary) StoreLogs(entries []*raft.Log) error {
	if err := w.take(); err != nil {
		return err
	}
	return w.store.StoreLogs(entries)
}

func (w *weary) DeleteRange(first, last uint64) error {
	if err := w.take(); err != nil {
		return err
	}
	return w.store.DeleteRange(first, last)
}

func (w *weary) Set(key, value []byte) error {
	if err := w.take(); err != nil {
		return err
	}
	return w.store.Set(key, value)
}

func (w *weary) SetUint64(key []byte, value uint64) error {
	if err := w.take(); err != nil {
		return err
	}
	return w.store.SetUint64(key, value)
}

// A node ends although its volume takes nothing. As soon as the volume is well, the files are free.
func TestEndWithoutVolume(t *testing.T) {
	c := formed(t, "1")
	node, ill := c.nodes["1"], c.volumes["1"]
	delete(c.nodes, "1") // it does not end in order
	t.Cleanup(ill.heal)
	ill.hang()
	if _, err := node.Propose(t.Context(), newOrder("mail-gateway")); err == nil {
		t.Error("the volume takes nothing, but the order counts")
	}
	node.stop()
	if err := <-node.ended; err == nil || !strings.Contains(err.Error(), "the volume of this node") {
		t.Errorf("the node ended with %v", err)
	}
	ill.heal()
	opened, err := openFiles(c.files("1"), raftLog(slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatal("the files are not free: ", err)
	}
	if err := opened.close(); err != nil {
		t.Error(err)
	}
}

// A node whose volume takes nothing any more counts as lost: the others go on, if need be with another
// leader, long before anybody halts for want of a current state. The node itself vouches for nothing that
// it has missed and says why. As soon as its volume is well, so is the node.
func TestVolume(t *testing.T) {
	troubles := map[string]func(*weary){"hangs": (*weary).hang, "is full": (*weary).fill}
	for name, trouble := range troubles {
		for _, leads := range []bool{true, false} {
			role := map[bool]string{true: "leader", false: "follower"}[leads]
			t.Run("that of the "+role+" "+name, func(t *testing.T) {
				c := formed(t, "1", "2", "3")
				ill, others := c.leader()
				if !leads {
					ill, others = others[0], []string{ill, others[1]}
				}
				t.Cleanup(c.volumes[ill].heal)
				trouble(c.volumes[ill])
				began, order := time.Now(), newOrder("mail-gateway")
				c.eventually("the others take an order", func() bool {
					_, err := c.nodes[others[0]].Propose(t.Context(), order)
					return err == nil
				})
				c.sees("mail-gateway", others...)
				took := time.Since(began).Round(100 * time.Millisecond)
				if t.Logf("the others go on after %s", took); took > 15*time.Second {
					t.Error("everything halts after 30 s, so half of that is allowed")
				}
				c.eventually("the node says why it does not vouch", func() bool {
					err := c.nodes[ill].Current()
					return err != nil && strings.Contains(err.Error(), "the volume of this node")
				})
				c.volumes[ill].heal()
				c.sees("mail-gateway", ill)
			})
		}
	}
}
