// The whole unit against the tests that every connector passes.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-connector/connectortest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// share is a directory that a test fills.
type share struct{ path string }

// Put implements connectortest.Source. The file appears with its whole content.
func (s share) Put(t *testing.T, name, content string) {
	t.Helper()
	place := filepath.Join(s.path, name)
	hidden := filepath.Join(filepath.Dir(place), ".new")
	must(t, os.MkdirAll(filepath.Dir(place), 0o700))
	must(t, os.WriteFile(hidden, []byte(content), 0o600))
	must(t, os.Rename(hidden, place))
}

// Remove implements connectortest.Source.
func (s share) Remove(t *testing.T, name string) {
	t.Helper()
	must(t, os.Remove(filepath.Join(s.path, name)))
}

// Away implements connectortest.Source.
func (s share) Away(t *testing.T, away bool) {
	t.Helper()
	from, to := s.path+".away", s.path
	if away {
		from, to = to, from
	}
	must(t, os.Rename(from, to))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheUnitIsAConnector(t *testing.T) {
	connectortest.Check(t, func(t *testing.T, _ *trusttest.Kernel) connectortest.Subject {
		source := share{filepath.Join(t.TempDir(), "share")}
		must(t, os.Mkdir(source.path, 0o700))
		return connectortest.Subject{
			Connector: files(), Source: source, Mode: "mapped", Settings: map[string]string{"FILES_DIR": source.path},
		}
	})
}
