// What a node keeps on its volume: the log of raft, its snapshots, and whose they are.

package replica

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/raft"
	raftboltdb "github.com/hashicorp/raft-boltdb/v2"
	"go.etcd.io/bbolt"
)

const (
	// lockTime is how long a node waits for one before it that still has the files.
	lockTime = 10 * time.Second
	// repeatTime is how long the same message of raft is not logged again.
	repeatTime = time.Minute
)

// memberKey is the place for the owner of the files, beside what raft keeps there.
var memberKey = []byte("mycelvion.member")

// files are the files of a node.
type files struct {
	log       *volume
	snapshots *raft.FileSnapshotStore
}

// openFiles opens or creates the files in a directory. The newest snapshot is enough: the other nodes
// have the same data, and texts that K14 has deleted must not stay in an older one.
func openFiles(directory string, logger hclog.Logger) (*files, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, fmt.Errorf("create the directory for the log: %w", err)
	}
	snapshots, err := raft.NewFileSnapshotStoreWithLogger(directory, 1, logger)
	if err != nil {
		return nil, fmt.Errorf("open the snapshots: %w", err)
	}
	log, err := raftboltdb.New(raftboltdb.Options{
		Path: filepath.Join(directory, "raft.db"), BoltOptions: &bbolt.Options{Timeout: lockTime},
	})
	if err != nil {
		return nil, fmt.Errorf("open the log: %w", err)
	}
	return &files{log: &volume{store: log}, snapshots: snapshots}, nil
}

// member returns which node of which cluster the files belong to, or nothing.
func (f *files) member() (member, error) {
	name, err := f.log.Get(memberKey)
	if err != nil && !errors.Is(err, raftboltdb.ErrKeyNotFound) {
		return member{}, fmt.Errorf("read whose files these are: %w", err)
	}
	return parseMember(string(name)), nil
}

// keepMember writes whose files these are.
func (f *files) keepMember(owner member) error {
	if err := f.log.Set(memberKey, []byte(owner.String())); err != nil {
		return fmt.Errorf("write whose files these are: %w", err)
	}
	return nil
}

// hasCommands reports whether the files hold anything that a cluster has decided or wanted to decide.
func (f *files) hasCommands() (bool, error) {
	snapshots, err := f.snapshots.List()
	if err != nil || len(snapshots) > 0 {
		return true, err
	}
	first, err := f.log.FirstIndex()
	if err != nil {
		return true, err
	}
	last, err := f.log.LastIndex()
	if err != nil {
		return true, err
	}
	for index := first; index > 0 && index <= last; index++ {
		var entry raft.Log
		if err := f.log.GetLog(index, &entry); err != nil || entry.Type == raft.LogCommand {
			return true, err
		}
	}
	return false, nil
}

// close releases the files.
func (f *files) close() error {
	return f.log.Close()
}

// journalist passes what raft logs to the log of the unit. It is an hclog.SinkAdapter.
type journalist struct {
	log *slog.Logger

	mu     sync.Mutex
	logged map[string]time.Time
}

// raftLog returns the logger for raft.
func raftLog(log *slog.Logger) hclog.Logger {
	logger := hclog.NewInterceptLogger(&hclog.LoggerOptions{Name: "raft", Level: hclog.Info, Output: io.Discard})
	logger.RegisterSink(&journalist{log: log, logged: map[string]time.Time{}})
	return logger
}

// names are what raft calls the things for which the logs of all components have one name.
var names = map[string]string{
	"peer": "node", "candidate": "node", "server-id": "node", "leader-id": "node", "last-leader-id": "node",
	"leader-address": "address", "last-leader-addr": "address", "server-addr": "address",
	"current-term": "term",
}

// Accept implements hclog.SinkAdapter. What raft calls an error is one attempt that failed; it goes on
// trying, twice a second. Whether that helps is a matter of Node.Current.
func (j *journalist) Accept(_ string, level hclog.Level, message string, arguments ...any) {
	if level < hclog.Info || j.repeats(message, arguments) {
		return
	}
	severity := slog.LevelInfo
	if level > hclog.Info {
		severity = slog.LevelWarn
	}
	j.log.Log(context.Background(), severity, "raft: "+message, translated(arguments)...)
}

// translated returns the names and values of a message as the unit logs them.
func translated(arguments []any) []any {
	result := slices.Clone(arguments)
	for index, argument := range result {
		if format, isFormat := argument.(hclog.Format); isFormat {
			result[index] = fmt.Sprintf(format[0].(string), format[1:]...)
		}
		if name, isText := argument.(string); isText && index%2 == 0 && names[name] != "" {
			result[index] = names[name]
		}
	}
	return result
}

// repeats reports whether the message was logged a short time ago. Its first argument, which is
// mostly the node it is about, makes it another one.
func (j *journalist) repeats(message string, arguments []any) bool {
	name := message + fmt.Sprint(arguments[:min(2, len(arguments))]...)
	j.mu.Lock()
	defer j.mu.Unlock()
	if time.Since(j.logged[name]) < repeatTime {
		return true
	}
	j.logged[name] = time.Now()
	return false
}
