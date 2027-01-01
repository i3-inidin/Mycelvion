//go:build unix

// Whose a file is.

package databases

import (
	"io/fs"
	"os"
	"syscall"
)

// isForeign reports whether a file belongs to somebody else than the user of this program. A file of which the
// system does not say whose it is counts as foreign.
func isForeign(information fs.FileInfo) bool {
	entry, known := information.Sys().(*syscall.Stat_t)
	return !known || int(entry.Uid) != os.Geteuid()
}
