// The file for the report as a document.

package main

import (
	"errors"
	"fmt"
	"os"
)

// file is a new file that waits for its content. Without a path there is none, and nothing is kept.
type file struct {
	open *os.File
}

// create makes the file before the check begins, so that a wrong path does not show only at its end. A file
// that exists already is not touched.
func create(path string) (file, error) {
	if path == "" {
		return file{}, nil
	}
	made, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // named by the person
	if err != nil {
		return file{}, fmt.Errorf("make a file for the report: %w", err)
	}
	return file{made}, nil
}

// write gives the file its content.
func (f file) write(content []byte) error {
	if f.open == nil {
		return nil
	}
	_, err := f.open.Write(content)
	if err := errors.Join(err, f.open.Close()); err != nil {
		return fmt.Errorf("keep the report: %w", err)
	}
	return nil
}

// discard removes the file again when there is no report.
func (f file) discard() error {
	if f.open == nil {
		return nil
	}
	return errors.Join(f.open.Close(), os.Remove(f.open.Name()))
}
