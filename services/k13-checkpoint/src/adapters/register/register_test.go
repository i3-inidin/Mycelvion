package register

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// open returns a register in an empty database.
func open(t *testing.T) *Register {
	t.Helper()
	migrations, err := fs.Sub(files, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	return &Register{storetest.Open(t, servicetest.New(t), migrations)}
}

// signed returns a checkpoint whose root depends on epoch and size.
func signed(t *testing.T, keys *checkpointtest.Signer, epoch, size uint64) checkpoints.Signed {
	t.Helper()
	root := wire.SHA256([]byte(strconv.FormatUint(epoch, 10) + "/" + strconv.FormatUint(size, 10)))
	return checkpoints.Signed{
		Tree: checkpoints.Tree{Epoch: epoch, Size: size, Root: root}, Created: wire.Now(), Keys: keys.Keys,
		Note: keys.Note(t, checkpoint.Checkpoint{Origin: checkpoint.Origin("test", epoch), Size: size, Root: root}),
	}
}

// add adds checkpoints one after the other.
func (r *Register) add(t *testing.T, after checkpoints.Tree, next ...checkpoints.Signed) {
	t.Helper()
	for _, each := range next {
		if err := r.Add(t.Context(), after, each); err != nil {
			t.Fatal(err)
		}
		after = each.Tree
	}
}

// newest returns the last checkpoint of all.
func (r *Register) newest(t *testing.T) (checkpoints.Signed, error) {
	t.Helper()
	return r.Last(t.Context(), checkpoints.Which{})
}

// same checks that a checkpoint came back as it was, with keys that open its note.
func same(t *testing.T, expected, found checkpoints.Signed, err error) {
	t.Helper()
	if err != nil || found.Tree != expected.Tree || !found.Created.Equal(expected.Created.Time) {
		t.Errorf("found %+v, %v, expected %+v", found.Tree, err, expected.Tree)
		return
	}
	said, err := checkpoint.Open(found.Note, checkpoint.Origin("test", found.Epoch), found.Keys...)
	if err != nil || said.Size != expected.Size || said.Root != expected.Root {
		t.Errorf("its note says %+v, %v", said, err)
	}
}

func TestWhatWasAddedIsFound(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	if _, err := register.newest(t); !errors.Is(err, checkpoints.ErrNotFound) {
		t.Errorf("the last one of none: %v", err)
	}
	if _, err := register.Find(t.Context(), 0, 8); !errors.Is(err, checkpoints.ErrNotFound) {
		t.Errorf("one of none: %v", err)
	}
	first, second := signed(t, keys, 1, 8), signed(t, checkpointtest.New(t, "2"), 1, 12)
	register.add(t, checkpoints.Tree{}, first, second)
	found, err := register.newest(t)
	same(t, second, found, err)
	for _, epoch := range []uint64{0, 1} {
		found, err = register.Find(t.Context(), epoch, 8)
		same(t, first, found, err)
	}
	if _, err := register.Find(t.Context(), 0, 9); !errors.Is(err, checkpoints.ErrNotFound) {
		t.Errorf("a size without a checkpoint: %v", err)
	}
}

// The entry is written together with the checkpoint or not at all.
func TestAChangeOfTheKeyComesWithItsCheckpoint(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	first, second := signed(t, keys, 1, 8), signed(t, checkpointtest.New(t, "2"), 1, 12)
	register.add(t, checkpoints.Tree{}, first)
	at := wire.At(time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC))
	change := checkpoints.KeyChange{
		Epoch: 1, Size: 8, Root: wire.SHA256(nil),
		Locked: []string{"k13.checkpoint/classical@1"}, LockedAt: at,
		Keys: []string{"k13.checkpoint/classical@2"}, Confirmed: true,
		Record: &checkpoints.Record{Signed: at, Instance: "k18-0", Sequence: 7, Hash: wire.SHA256(nil)},
	}
	if err := register.Add(t.Context(), checkpoints.Tree{}, second, change); !errors.Is(err, checkpoints.ErrOvertaken) {
		t.Errorf("after another checkpoint: %v", err)
	}
	if err := register.Add(t.Context(), first.Tree, second, change); err != nil {
		t.Fatal(err)
	}
	empty := string(wire.SHA256(nil))
	entry := `system.checkpoint_key@1 {"epoch":1,"size":8,"root":"` + empty +
		`","locked_keys":["k13.checkpoint/classical@1"],"locked_at":"2026-12-31T12:00:00.000Z",` +
		`"keys":["k13.checkpoint/classical@2"],"confirmed":true,"signed_at":"2026-12-31T12:00:00.000Z",` +
		`"journal_instance":"k18-0","journal_sequence":7,"journal_hash":"` + empty + `"}`
	if entries := register.Stamps().written(t); !slices.Equal(entries, []string{entry}) {
		t.Errorf("entries %q", entries)
	}
}

func TestANewEpochFollowsTheOldOne(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	old, current := signed(t, keys, 1, 8), signed(t, keys, 2, 1)
	register.add(t, checkpoints.Tree{}, old, current)
	found, err := register.newest(t)
	same(t, current, found, err)
	found, err = register.Find(t.Context(), 1, 8)
	same(t, old, found, err)
	if _, err := register.Find(t.Context(), 0, 8); !errors.Is(err, checkpoints.ErrNotFound) {
		t.Errorf("the size of the old epoch in the new one: %v", err)
	}
}

func TestOneOfManyFollowsACheckpoint(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	first := signed(t, keys, 1, 8)
	register.add(t, checkpoints.Tree{}, first)
	const rivals = 5
	results := make(chan error, rivals)
	for index := range uint64(rivals) {
		next := signed(t, keys, 1, 9+index)
		go func() { results <- register.Add(t.Context(), first.Tree, next) }()
	}
	added := 0
	for range rivals {
		switch err := <-results; {
		case err == nil:
			added++
		case !errors.Is(err, checkpoints.ErrOvertaken):
			t.Error(err)
		}
	}
	if added != 1 {
		t.Errorf("%d checkpoints follow the same one", added)
	}
	if err := register.Add(t.Context(), checkpoints.Tree{}, first); !errors.Is(err, checkpoints.ErrOvertaken) {
		t.Errorf("a first one after others: %v", err)
	}
}

func TestAKeyIsKeptOnce(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	register.add(t, checkpoints.Tree{}, signed(t, keys, 1, 8), signed(t, keys, 1, 9))
	var count int
	err := register.store.Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM keys").Scan(&count)
	})
	if err != nil || count != 2 {
		t.Errorf("%d keys, %v", count, err)
	}
}

func TestWhatWasKeptOutsideGetsItsPlace(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	first, last := signed(t, keys, 1, 8), signed(t, keys, 1, 12)
	register.add(t, checkpoints.Tree{}, first, last)
	stamp := over(1, 10)
	known := checkpoints.Known{
		Signed: signed(t, keys, 1, 10), Provider: stamp.Provider, Token: stamp.Token, Stamped: stamp.Time,
	}
	for range 2 {
		if err := register.Keep(t.Context(), known); err != nil {
			t.Fatal(err)
		}
	}
	found, err := register.Find(t.Context(), 1, 10)
	same(t, known.Signed, found, err)
	found, err = register.newest(t)
	same(t, last, found, err)
	covering, err := register.Stamps().Covering(t.Context(), first.Tree)
	if err != nil || covering.Size != 10 || !covering.Time.Equal(stamp.Time.Time) ||
		string(covering.Token) != string(stamp.Token) {
		t.Errorf("the first checkpoint is covered by %+v, %v", covering, err)
	}
	known.Root = first.Root
	if err := register.Keep(t.Context(), known); !errors.Is(err, checkpoints.ErrContradiction) {
		t.Errorf("another tree of the same size: %v", err)
	}
}

func TestATimeStampStaysWithItsNote(t *testing.T) {
	register, keys := open(t), checkpointtest.New(t, "1")
	first, stamp := signed(t, keys, 1, 8), over(1, 8)
	register.add(t, checkpoints.Tree{}, first)
	again := checkpoints.Known{
		Signed: signed(t, checkpointtest.New(t, "2"), 1, 8), Provider: stamp.Provider, Token: stamp.Token,
		Stamped: stamp.Time,
	}
	if err := register.Keep(t.Context(), again); err != nil {
		t.Fatal(err)
	}
	found, err := register.newest(t)
	same(t, first, found, err)
	register.Stamps().uncovered(t, 1, 8)
}
