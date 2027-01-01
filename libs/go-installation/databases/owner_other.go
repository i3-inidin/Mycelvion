//go:build !unix

// Systems on which the rights of the directory protect the files, such as Windows.

package databases

import "io/fs"

// isForeign reports nothing, because the system does not say whose a file is.
func isForeign(fs.FileInfo) bool {
	return false
}
