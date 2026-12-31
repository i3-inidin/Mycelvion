// What surrounds a stamper in its tests: checkpoints that a test signs, a register in memory, an authority
// that a test can switch off, and those who hear of a time stamp.

package stamps_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// interval is the time between two time stamps.
const interval = 15 * time.Minute

// errDown is the failure of whatever a test has taken away.
var errDown = errors.New("no answer")

// stage implements every port of a stamper.
type stage struct {
	t     *testing.T
	begin time.Time

	mu     sync.Mutex
	signed []checkpoints.Signed
	kept   []stamps.Stamp
	gap    *stamps.Gap
	// down has the operations that fail, and how.
	down  map[string]error
	asked int
	// written are the entries for the evidence chain, and heard the events, in short words.
	written, heard []string
}

// fail lets an operation fail from now on; without a failure it works again.
func (s *stage) fail(operation string, failure error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down[operation] = failure
}

// sign adds a checkpoint with one entry more than the one before it, or with one in a new epoch.
func (s *stage) sign(epoch uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := checkpoints.Tree{Epoch: epoch, Size: 1}
	if count := len(s.signed); count > 0 && s.signed[count-1].Epoch == epoch {
		next.Size = s.signed[count-1].Size + 1
	}
	s.signed = append(s.signed, checkpoints.Signed{
		Tree: next, Note: fmt.Appendf(nil, "%d/%d", epoch, next.Size), Created: wire.Now(),
	})
}

// use locks the stage, which the caller unlocks, and returns how the operation fails, or nil.
func (s *stage) use(operation string) error {
	s.mu.Lock()
	return s.down[operation]
}

// seen returns how often the authority was asked, which time stamps are kept, and what was heard.
func (s *stage) seen() (asked int, kept []stamps.Stamp, heard []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked, slices.Clone(s.kept), slices.Clone(s.heard)
}

func (s *stage) State(context.Context) (stamps.State, error) {
	defer s.mu.Unlock()
	if err := s.use("state"); err != nil {
		return stamps.State{}, err
	}
	state := stamps.State{Gap: s.gap}
	if len(s.signed) == 0 {
		return state, nil
	}
	state.Checkpoint = s.signed[len(s.signed)-1]
	if len(s.kept) > 0 {
		state.Stamp = s.kept[len(s.kept)-1]
	}
	for _, each := range s.signed {
		if each.Epoch > state.Stamp.Epoch || (each.Epoch == state.Stamp.Epoch && each.Size > state.Stamp.Size) {
			state.Since = each.Created
			break
		}
	}
	return state, nil
}

func (s *stage) Covering(context.Context, checkpoints.Tree) (stamps.Stamp, error) {
	return stamps.Stamp{}, errors.New("a stamper never looks for an old time stamp")
}

func (s *stage) Add(_ context.Context, stamp stamps.Stamp, entries ...stamps.Entry) (bool, error) {
	defer s.mu.Unlock()
	if err := s.use("add"); err != nil {
		return false, err
	}
	for _, each := range s.kept {
		if each.Epoch == stamp.Epoch && each.Size == stamp.Size {
			return false, nil
		}
	}
	s.kept, s.gap = append(s.kept, stamp), nil
	s.write(entries)
	return true, nil
}

func (s *stage) Begin(_ context.Context, gap stamps.Gap, entries ...stamps.Entry) error {
	defer s.mu.Unlock()
	if err := s.use("begin"); err != nil {
		return err
	}
	if s.gap == nil {
		s.gap = &gap
		s.write(entries)
	}
	return nil
}

// write keeps entries if the catalogue knows them in this form. The caller holds the lock.
func (s *stage) write(entries []stamps.Entry) {
	for _, entry := range entries {
		kind, known := evidence.Types.EvidenceType(entry.Type)
		text, err := json.Marshal(entry.Fields)
		if !known || err != nil {
			s.t.Errorf("entry %+v: %v", entry, err)
			continue
		}
		if err := kind.CheckFields(text); err != nil {
			s.t.Error(err)
		}
		var said struct {
			Epoch    uint64         `json:"epoch"`
			Size     uint64         `json:"size"`
			Provider string         `json:"provider"`
			Hash     wire.Hash      `json:"token_hash"`
			From     wire.Timestamp `json:"from"`
			To       wire.Timestamp `json:"to"`
			Reason   string         `json:"reason"`
		}
		if err := json.Unmarshal(text, &said); err != nil {
			s.t.Error(err)
		}
		switch {
		case said.Reason != "":
			s.written = append(s.written, "gap "+s.period(said.From, said.To)+" "+said.Reason)
		case said.Hash == wire.SHA256(fmt.Appendf(nil, "token over %d", said.Size)) && said.Provider == "authority":
			s.written = append(s.written, fmt.Sprintf("stamp %d/%d", said.Epoch, said.Size))
		default:
			s.t.Errorf("entry %s", text)
		}
	}
}

// period returns from when until when something was, counted from the beginning of the test.
func (s *stage) period(from, to wire.Timestamp) string {
	if to.IsZero() {
		return from.Sub(s.begin).String() + " open"
	}
	return from.Sub(s.begin).String() + " " + to.Sub(s.begin).String()
}

func (s *stage) Stamp(_ context.Context, text []byte) (stamps.Stamp, error) {
	defer s.mu.Unlock()
	err := s.use("authority")
	s.asked++
	if err != nil {
		return stamps.Stamp{}, err
	}
	last := s.signed[len(s.signed)-1]
	if string(text) != string(last.Note) {
		s.t.Errorf("asked for %q, not for the last checkpoint %q", text, last.Note)
	}
	token := fmt.Appendf(nil, "token over %d", last.Size)
	return stamps.Stamp{Provider: "authority", Token: token, Time: wire.Now()}, nil
}

func (s *stage) publish(_ context.Context, kind string, data any) error {
	defer s.mu.Unlock()
	if err := s.use("publish"); err != nil {
		return err
	}
	text, err := json.Marshal(data)
	s.heard = append(s.heard, kind+" "+string(text))
	return err
}

// start lets a stamper run, which looks at once and then every 5 seconds, and returns how to end it.
func (s *stage) start() (running *stamps.Stamper, end func()) {
	s.t.Helper()
	ctx, cancel := context.WithCancel(s.t.Context())
	ports := stamps.Ports{Register: s, Authority: s, Publish: s.publish}
	running = stamps.New(interval, ports, slog.New(slog.DiscardHandler))
	ended := make(chan error, 1)
	go func() { ended <- running.Run(ctx) }()
	return running, func() {
		cancel()
		if err := <-ended; err != nil {
			s.t.Error(err)
		}
	}
}

// run runs a test with its own clock.
func run(t *testing.T, test func(of *stage)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		test(&stage{t: t, begin: time.Now(), down: map[string]error{}})
	})
}

// expect checks which entries were written.
func (s *stage) expect(entries ...string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.written, entries) {
		s.t.Errorf("written %q, expected %q", s.written, entries)
	}
}
