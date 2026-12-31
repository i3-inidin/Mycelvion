// Package directory reads the files in a directory as the items of a source (ADR-0044). The directories at the
// top are the containers, to which an administrator maps readers.
package directory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
)

// longest is the length of a path in characters above which K09 takes no item.
const longest = 512

var (
	// errEmpty says that nothing is in the directory, as where no share is connected.
	errEmpty = errors.New("the directory has no files")
	// errChanged says that a file is not the one any more that the sync has seen. The next one tries it again.
	errChanged = errors.New("the file has changed meanwhile")
)

// Directory implements connector.Adapter. It opens the directory anew for every question, because a share
// can be connected again at any time.
type Directory struct{ path string }

// visitor is told about every file.
type visitor func(connector.Change) error

// New returns the adapter for the directory with this path.
func New(path string) *Directory {
	return &Directory{path: path}
}

// Changes implements connector.Adapter. A directory knows nothing about its past: there is no token, and
// every visit shows everything. One without any file counts as a share that is not connected.
func (d *Directory) Changes(ctx context.Context, _ string, visit func(connector.Change) error) (string, error) {
	top, err := os.OpenRoot(d.path)
	if err != nil {
		return "", away(err)
	}
	defer func() { _ = top.Close() }()
	names, err := list(top)
	if err != nil {
		return "", away(err)
	}
	isEmpty := true
	err = walk(ctx, top, names, "", func(change connector.Change) error {
		isEmpty = false
		return visit(change)
	})
	if err == nil && isEmpty {
		err = away(errEmpty)
	}
	return "", err
}

// Content implements connector.Adapter.
func (d *Directory) Content(_ context.Context, item connector.Item) (io.ReadCloser, error) {
	top, err := os.OpenRoot(d.path)
	if err != nil {
		return nil, away(err)
	}
	defer func() { _ = top.Close() }()
	content, err := reach(top, item.ID, item.Version)
	switch {
	case isGone(err):
		return nil, missing(top)
	case err != nil:
		return nil, unnamed(err)
	}
	return content, nil
}

// missing says what it means that an item is not there: it is gone, or the share is.
func missing(top *os.Root) error {
	names, err := list(top)
	if err == nil && len(names) == 0 {
		err = errEmpty
	}
	if err != nil {
		return away(err)
	}
	return connector.ErrGone
}

// walk visits the files among these names, and those in the directories among them.
func walk(ctx context.Context, at *os.Root, names []string, place string, visit visitor) error {
	for _, name := range names {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err := look(ctx, at, name, path.Join(place, name), visit); err != nil {
			return err
		}
	}
	return nil
}

// look visits a file or the files below a directory. Links and everything else that is no file are not there.
func look(ctx context.Context, at *os.Root, name, place string, visit visitor) error {
	info, err := at.Lstat(name)
	switch {
	case err != nil:
		return passed(err)
	case !info.IsDir() && !info.Mode().IsRegular():
		return nil
	case !info.IsDir() || utf8.RuneCountInString(place) > longest:
		// Nothing below a directory with such a path can be an item. It stands for all of that, so that
		// somebody hears of it.
		return visit(connector.Change{Item: item(place, info)})
	}
	below, err := enter(at, name)
	if err != nil {
		return passed(err)
	}
	defer func() { _ = below.Close() }()
	names, err := list(below)
	if err != nil {
		return passed(err)
	}
	return walk(ctx, below, names, place, visit)
}

// list returns the names in a directory, without those that are hidden or that Office uses as locks.
func list(at *os.Root) ([]string, error) {
	self, err := at.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = self.Close() }()
	names, err := self.Readdirnames(-1)
	slices.Sort(names)
	return slices.DeleteFunc(names, func(name string) bool {
		return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$")
	}), err
}

// enter opens a directory in another one, but only if it is a directory itself. A link could lead from a
// container that many may read into one that few may read.
func enter(above *os.Root, name string) (*os.Root, error) {
	seen, err := above.Lstat(name)
	if err == nil && !seen.IsDir() {
		err = fs.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	below, err := above.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := below.Stat(".")
	if err == nil && !os.SameFile(seen, opened) {
		err = fs.ErrNotExist
	}
	if err != nil {
		return nil, errors.Join(err, below.Close())
	}
	return below, nil
}

// reach opens a file by its path, one directory after the other.
func reach(at *os.Root, place, wanted string) (*file, error) {
	name, rest, isBelow := strings.Cut(place, "/")
	if !isBelow {
		return open(at, name, wanted)
	}
	below, err := enter(at, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = below.Close() }()
	return reach(below, rest, wanted)
}

// file is an open file. Its content counts only if it is still the same after somebody has read it.
type file struct {
	*os.File

	version string
}

// open opens a file in the version that a sync has seen, but no link and nothing that waits for a writer.
func open(at *os.Root, name, wanted string) (*file, error) {
	seen, err := at.Lstat(name)
	if err == nil && !seen.Mode().IsRegular() {
		err = fs.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	content, err := at.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := content.Stat()
	switch {
	case err != nil:
	case !os.SameFile(seen, opened):
		err = fs.ErrNotExist
	case version(opened) != wanted:
		err = errChanged
	}
	if err != nil {
		return nil, errors.Join(err, content.Close())
	}
	return &file{content, wanted}, nil
}

// Close closes the file and says whether it has changed since it was opened.
func (f *file) Close() error {
	now, err := f.Stat()
	if err == nil && version(now) != f.version {
		err = errChanged
	}
	return errors.Join(err, f.File.Close())
}

// item describes a file. One at the top is in no container.
func item(place string, info fs.FileInfo) connector.Item {
	container, _, isInside := strings.Cut(place, "/")
	if !isInside {
		container = ""
	}
	return connector.Item{
		ID: place, Version: version(info), Container: container, MediaType: mediaType(info.Name()),
		Title: info.Name(), Modified: info.ModTime(), Size: info.Size(),
	}
}

// version says in which state a file is. The time at which its entry changed last covers what the rest does
// not: another owner, other rights, and a copy that keeps the time of its original.
func version(info fs.FileInfo) string {
	var changed int64
	if entry, known := info.Sys().(*syscall.Stat_t); known {
		changed = entry.Ctim.Nano()
	}
	return fmt.Sprintf("%x-%x-%x", info.ModTime().UnixNano(), changed, info.Size())
}

// isGone reports whether an item is not there any more. One that the unit may not read counts as gone too,
// because whoever took that right away wanted it so.
func isGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission)
}

// passed is for an error while the unit goes through the directory. What is gone is passed over. After any
// other error nobody knows what is there, and K09 must not take the rest for all there is.
func passed(err error) error {
	if isGone(err) {
		return nil
	}
	return away(err)
}

// away says that the directory cannot be read.
func away(err error) error {
	return fmt.Errorf("%w: %w", connector.ErrAway, unnamed(err))
}

// unnamed takes the name of the file out of an error, because errors reach the log.
func unnamed(err error) error {
	if named, isNamed := errors.AsType[*fs.PathError](err); isNamed {
		return named.Err
	}
	return err
}
