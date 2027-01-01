// The file with the configuration of the server.

package events

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// Configure writes the configuration of the server into a new file. A file that is there already stays as it
// is, and the item says how it differs from what the units need. With an error the item is Unknown.
func Configure(path string, server transport.Server, units []transport.Unit) (transport.Item, error) {
	item := transport.Item{Name: "configuration " + path, State: transport.Unknown}
	wanted, err := transport.Configuration(server, units)
	if err != nil {
		return item, fmt.Errorf("the rights on the event transport: %w", err)
	}
	found, err := os.ReadFile(path) //nolint:gosec // the person who starts the program names the file
	if errors.Is(err, fs.ErrNotExist) {
		if err := create(path, wanted); err != nil {
			return item, err
		}
		item.State = transport.Made
		return item, nil
	}
	if err != nil {
		return item, fmt.Errorf("read the configuration of the event transport: %w", err)
	}
	item.Differences, err = transport.Compare(found, wanted)
	if err != nil {
		return item, fmt.Errorf("%s is no configuration that this program has written: %w", path, err)
	}
	item.State = transport.Right
	if len(item.Differences) > 0 {
		item.State = transport.Different
	}
	return item, nil
}

// create writes a new file, for its owner only. It gets its name when everything is in it and on the disk, so
// nobody finds half a configuration there.
func create(path string, content []byte) error {
	made, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".new-*")
	if err != nil {
		return fmt.Errorf("make the file for the configuration of the event transport: %w", err)
	}
	_, err = made.Write(content)
	if err = errors.Join(err, made.Sync(), made.Close()); err == nil {
		err = os.Rename(made.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("keep the configuration of the event transport: %w", errors.Join(err, os.Remove(made.Name())))
	}
	return nil
}
