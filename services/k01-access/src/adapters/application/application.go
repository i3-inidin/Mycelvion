// Package application has the files of the web application, the unit k01-web (K01 LLD part 4, 3.1). They
// come with the program, in the same image. The program knows by their digest which ones belong to it, and
// reads them once, at its start.
package application

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

const (
	pageFile = "index.html"
	assets   = "assets/"
)

// types are the media types of the files that the page is made of, as k01.web.v1 names them.
var types = map[string]string{
	".css": "text/css; charset=utf-8",
	".js":  "text/javascript; charset=utf-8",
	".svg": "image/svg+xml",
	".txt": "text/plain; charset=utf-8",
}

// Application is the web application, as it was built.
type Application struct {
	page  []byte
	files map[string][]byte
}

// Load reads the files. Unless they are exactly those with which the program was built, there is no
// application: a page without its script or with one of somebody else must never reach anybody.
func Load(files fs.FS, digest string) (*Application, error) {
	if digest == "" {
		return nil, errors.New("this program was built without the web application")
	}
	read := map[string][]byte{}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		read[name], err = fs.ReadFile(files, name)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the web application: %w", err)
	}
	if found := Digest(read); found != digest {
		return nil, fmt.Errorf("the web application is damaged or belongs to another version: "+
			"its %d files have the digest %s, not %s", len(read), found, digest)
	}
	made := &Application{page: read[pageFile], files: map[string][]byte{}}
	if len(made.page) == 0 {
		return nil, errors.New("the web application has no page")
	}
	delete(read, pageFile)
	for name, content := range read {
		file, isAsset := strings.CutPrefix(name, assets)
		if !isAsset || types[path.Ext(file)] == "" {
			return nil, fmt.Errorf("the web application has the file %s, which nobody can get", name)
		}
		made.files[file] = content
	}
	return made, nil
}

// Digest returns the digest of a set of files by their names. The Dockerfile of the unit works it out with
// sha256sum, so it is the SHA-256 of what this program prints about all files in the order of their names.
func Digest(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var list strings.Builder
	for _, name := range names {
		fmt.Fprintf(&list, "%x  %s\n", sha256.Sum256(files[name]), name)
	}
	whole := sha256.Sum256([]byte(list.String()))
	return hex.EncodeToString(whole[:])
}

// Page returns the page with which the application begins, at each of its addresses.
func (a *Application) Page() []byte { return a.page }

// File returns one of the files that the page is made of with its media type, or nothing.
func (a *Application) File(name string) (content []byte, mediaType string, found bool) {
	content, found = a.files[name]
	return content, types[path.Ext(name)], found
}
