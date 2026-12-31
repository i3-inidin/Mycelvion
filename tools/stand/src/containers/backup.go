// The backup that an operator makes of an installation, and how it is put back (docs/operations/restore.md).

package containers

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// chain is the unit whose database and log are the evidence chain, and logSetting names the directory of
	// the log.
	chain      = "k13"
	logSetting = "LOG_DIR"
	// copies is where the container of the database keeps the copies of its databases.
	copies = "/data/backup"
	// keyService has the key store for development in a file. The store and the database belong together (K18
	// LLD 6.2).
	keyService = "k18"
	keyFile    = "keys.json"
	// guardians begin with an empty database, never with a copy (K20 LLD 2.5).
	guardians = "k20"
	// checkpoints is the unit that knows how far the evidence chain was, and erasures the one that knows who was
	// erased. As long as the chain is whole, their databases stay as they are.
	checkpoints = "k13-checkpoint"
	erasures    = "k17"
	// brokenOff is the file with the note about something that has not come to its end.
	brokenOff = "unfinished"

	// dump copies the databases that it is given, one after the other.
	dump = `mkdir -p "$0"
for each in "$@"; do pg_dump --username postgres --format custom --file "$0/$each" "$each"; done`
	// load makes them anew from their copies. If one has no copy, it fails.
	load = remake + `
	pg_restore --username postgres --exit-on-error --dbname "$each" "$0/$each"
done`
	// empty makes them anew without anything in them.
	empty = remake + `
done`
	remake = `for each in "$@"; do
	dropdb --username postgres --if-exists --force "$each"
	createdb --username postgres --owner "$each" "$each"`
)

// Backup copies all databases, the key store and then the log of the evidence chain, while everything goes on. The
// other way round the copy of a database could know entries that the copy of the log does not have, and that looks
// like a loss. For the same reason the database of the evidence chain is the last one. The log does not change
// while it is copied, as in a snapshot of its volume.
func (s *Stand) Backup(ctx context.Context) error {
	copied, _ := s.databases()
	if err := s.inDatabase(ctx, dump, copied); err != nil {
		return err
	}
	if err := copyFile(s.path("backup.keys"), s.keys()); err != nil {
		return err
	}
	if err := s.Freeze(ctx, chain); err != nil {
		return err
	}
	// Whatever becomes of the copy, the unit goes on.
	return errors.Join(replace(s.path("backup"), s.log()), s.Thaw(ctx, chain))
}

// PutBack puts the databases and the key store of the last backup in the place of those that there are, and on
// request the log of the evidence chain. Without the log, the database that knows how far the chain was and the one
// that knows who was erased stay as they are. Nobody may work with them at that time. The server of the databases
// goes on, so it keeps its own settings.
func (s *Stand) PutBack(ctx context.Context, withLog bool) error {
	copied, anew := s.databases()
	if !withLog {
		copied = s.without(copied, checkpoints, erasures)
	}
	if err := s.inDatabase(ctx, load, copied); err != nil {
		return err
	}
	if err := s.inDatabase(ctx, empty, anew); err != nil {
		return err
	}
	if err := copyFile(s.keys(), s.path("backup.keys")); err != nil {
		return err
	}
	if withLog {
		return replace(s.log(), s.path("backup"))
	}
	return nil
}

// without leaves the databases of some units out.
func (s *Stand) without(names []string, workloads ...string) []string {
	return slices.DeleteFunc(names, func(name string) bool {
		return slices.ContainsFunc(s.installation.Units, func(unit installation.Unit) bool {
			return slices.Contains(workloads, unit.Workload) && databaseOf(unit) == name
		})
	})
}

// databases returns the names of the databases that belong into a backup, and of those that begin empty. The one
// of the evidence chain is the last one. The one that knows who was erased comes right before it, because it may
// be ahead of those that ask it, and never behind.
func (s *Stand) databases() (copied, anew []string) {
	for _, unit := range s.installation.Units {
		switch {
		case unit.Keeper != unit.Workload || unit.Workload == chain || unit.Workload == erasures:
		case strings.HasPrefix(unit.Workload, guardians):
			anew = append(anew, databaseOf(unit))
		default:
			copied = append(copied, databaseOf(unit))
		}
	}
	return append(copied, erasures, chain), anew
}

// inDatabase runs a script in the container of the database for some databases.
func (s *Stand) inDatabase(ctx context.Context, script string, names []string) error {
	return s.compose(ctx, append([]string{
		"exec", "--no-TTY", databaseName, "sh", "-ec", script, copies,
	}, names...)...)
}

// log returns where the log of the evidence chain is.
func (s *Stand) log() string {
	return s.path(kept(chain, installation.Volume{Setting: logSetting}))
}

// keys returns where the key store is.
func (s *Stand) keys() string {
	return s.path("identity", s.place(keyService), keyFile)
}

// copyFile makes a file a copy of another one.
func copyFile(target, source string) error {
	text, err := os.ReadFile(source) //nolint:gosec // a file of the stand
	if err != nil {
		return err
	}
	return os.WriteFile(target, text, 0o600) //nolint:gosec // both are files of the stand
}

// replace makes a directory a copy of another one.
func replace(target, source string) error {
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return os.CopyFS(target, os.DirFS(source))
}

// Unfinished notes that something has begun after which the installation is of no use if it breaks off, and
// returns what takes the note away again.
func (s *Stand) Unfinished(what string) (finished func() error, err error) {
	place := s.path(brokenOff)
	return func() error { return os.Remove(place) }, os.WriteFile(place, []byte(what), 0o600)
}

// Usable returns an error if something has broken off. What a check finds then would be its result and not one of
// the units.
func (s *Stand) Usable() error {
	what, err := os.ReadFile(s.path(brokenOff))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	}
	return fmt.Errorf("%s has broken off, so nothing here says anything any more: stop the stand and start it", what)
}

// Set changes settings of a unit, named without the prefix of its component, and starts it again with them. An
// empty value takes a setting out.
func (s *Stand) Set(ctx context.Context, workload string, settings map[string]string) error {
	index := slices.IndexFunc(s.installation.Units, func(unit installation.Unit) bool {
		return unit.Workload == workload
	})
	if index < 0 {
		return fmt.Errorf("there is no unit %s", workload)
	}
	unit := s.installation.Units[index]
	err := changed(s.path("compose.json"), func(content *file) error {
		for _, place := range unit.Places() {
			environment := content.Services[place].Environment
			for name, value := range settings {
				if value == "" {
					delete(environment, setting(unit, name))
				} else {
					environment[setting(unit, name)] = value
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.compose(ctx, append([]string{"up", "--detach", "--no-deps"}, unit.Places()...)...); err != nil {
		return err
	}
	return s.await(ctx, []installation.Unit{unit})
}

// Configure changes a property of the configuration document of a unit, which reads it when it starts.
func (s *Stand) Configure(workload, property string, value any) error {
	place := s.path("configuration", workload, "configuration.json")
	return changed(place, func(document *map[string]jsontext.Value) (err error) {
		(*document)[property], err = json.Marshal(value)
		return err
	})
}

// changed changes a JSON file.
func changed[T any](place string, change func(content *T) error) error {
	text, err := os.ReadFile(place) //nolint:gosec // a file of the stand
	if err != nil {
		return err
	}
	var content T
	if err := json.Unmarshal(text, &content); err != nil {
		return err
	}
	if err := change(&content); err != nil {
		return err
	}
	text, err = json.Marshal(content, json.Deterministic(true), jsontext.Multiline(true))
	if err != nil {
		return err
	}
	return os.WriteFile(place, text, 0o600)
}
