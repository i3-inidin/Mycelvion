// Package files keeps the state of the stand-in and hands out credentials as files, the way an
// installer does it for a real installation.
package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// State is the file with the authority and its records.
type State struct {
	path string
}

// OpenState returns the state file in a directory and its content, which is empty at the first start.
func OpenState(directory string) (*State, []byte, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, nil, fmt.Errorf("prepare state directory: %w", err)
	}
	opened := &State{path: filepath.Join(directory, "authority.json")}
	content, err := os.ReadFile(opened.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("read state: %w", err)
	}
	return opened, content, nil
}

// Save replaces the state as a whole.
func (s *State) Save(state []byte) error {
	return replace(s.path, state)
}

// WriteCredential puts a credential into the directory of the component it is for.
func WriteCredential(directory, component, secret string) error {
	own := filepath.Join(directory, component)
	if err := os.MkdirAll(own, 0o700); err != nil {
		return fmt.Errorf("prepare credential directory: %w", err)
	}
	return replace(filepath.Join(own, "credential"), []byte(secret))
}

// WriteBundleKey puts the key that verifies the trust bundle beside the credential of a component.
func WriteBundleKey(directory, component string, key []byte) error {
	own := filepath.Join(directory, component)
	if err := os.MkdirAll(own, 0o700); err != nil {
		return fmt.Errorf("prepare credential directory: %w", err)
	}
	return replace(filepath.Join(own, "bundle-key.pem"), key)
}

// replace writes a file under another name first, so a crash leaves either the old or the new one.
func replace(path string, content []byte) error {
	draft := path + ".new"
	if err := os.WriteFile(draft, content, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(draft, path); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}
