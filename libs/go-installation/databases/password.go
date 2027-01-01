// The files with the passwords of the logins.

package databases

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// file returns where the password of a login is: a directory for each database, so that whoever runs the
// units can give each of them only its own.
func file(directory, workload string) string {
	return filepath.Join(directory, workload, "password")
}

// firstPassword returns the password for a login that is still missing: a new one that it keeps first, or that
// of its file, when the program ended after it had written the file and before it could make the login.
func firstPassword(path string) (string, error) {
	found, err := readPassword(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		password := newPassword()
		return password, writePassword(path, password)
	case err != nil:
		return "", err
	case found.foreign:
		return "", fmt.Errorf("%w: %s belongs to somebody else", ErrFileUnfit, path)
	case found.rights&0o077 != 0:
		return "", fmt.Errorf("%w: others than its owner can read %s", ErrFileUnfit, path)
	case !isOwn(found.password):
		return "", fmt.Errorf("%w: %s holds no whole password of this program", ErrFileUnfit, path)
	}
	return found.password, nil
}

// keptPassword returns the password of a login that exists, and whether everybody can read its file. Who else
// may read it is the decision of whoever runs the units, because they need it.
func keptPassword(path string) (password string, open bool, err error) {
	found, err := readPassword(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, fmt.Errorf("%w: %s is missing", ErrFileMissing, path)
	case err == nil && found.password == "":
		return "", false, fmt.Errorf("%w: %s is empty", ErrFileMissing, path)
	}
	return found.password, found.rights&0o007 != 0, err
}

// kept is a file with a password.
type kept struct {
	password string
	// rights say who may use the file. On Windows nobody can tell from the file, so there it has none.
	rights fs.FileMode
	// foreign is true when the file belongs to somebody else than the user of this program.
	foreign bool
}

// readPassword returns the password in a file, and whose it is. Both come from the same open file, so nobody can
// put another one in its place in between.
func readPassword(path string) (kept, error) {
	opened, err := os.Open(path) //nolint:gosec // the person who prepares the installation names the directory
	if err != nil {
		return kept{}, fmt.Errorf("read a password: %w", err)
	}
	information, err := opened.Stat()
	var text []byte
	if err == nil {
		text, err = io.ReadAll(opened)
	}
	if err := errors.Join(err, opened.Close()); err != nil {
		return kept{}, fmt.Errorf("read a password: %w", err)
	}
	found := kept{
		password: strings.TrimSpace(string(text)), rights: information.Mode().Perm(), foreign: isForeign(information),
	}
	if runtime.GOOS == "windows" {
		found.rights = 0
	}
	return found, nil
}

// writePassword keeps a password in a new file that only its owner can read. It never writes into a file that
// is there already. The file and its name are on the disk when the function returns, because the login comes
// after it.
func writePassword(path, password string) error {
	directory := filepath.Dir(path)
	if err := makeDirectory(directory); err != nil {
		return fmt.Errorf("make the directory of a password: %w", err)
	}
	made, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // as above
	if err != nil {
		return fmt.Errorf("make the file of a password: %w", err)
	}
	_, err = made.WriteString(password)
	if err = errors.Join(err, made.Sync(), made.Close()); err != nil {
		// Half a password must not count as one the next time.
		return fmt.Errorf("keep a password: %w", errors.Join(err, os.Remove(path)))
	}
	return keepNames(directory)
}

// makeDirectory makes a directory for its owner only, and those above it that are missing. The name of each
// new one is on the disk when the function returns.
func makeDirectory(path string) error {
	above := filepath.Dir(path)
	err := os.Mkdir(path, 0o700)
	if errors.Is(err, fs.ErrNotExist) && above != path {
		if err := makeDirectory(above); err != nil {
			return err
		}
		err = os.Mkdir(path, 0o700)
	}
	switch {
	case errors.Is(err, fs.ErrExist):
		return nil
	case err != nil:
		return err
	}
	return keepNames(above)
}

// keepNames waits until the names of the files in a directory are on the disk. Without that, a loss of power
// could take away a file whose content is there already. Windows has no such operation for a directory.
func keepNames(directory string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	opened, err := os.Open(directory) //nolint:gosec // the directory of a file that this package has made
	if err != nil {
		return fmt.Errorf("keep the names in a directory: %w", err)
	}
	if err := errors.Join(opened.Sync(), opened.Close()); err != nil {
		return fmt.Errorf("keep the names in a directory: %w", err)
	}
	return nil
}
