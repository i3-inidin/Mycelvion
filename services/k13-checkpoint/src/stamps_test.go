// Time stamps from an authority that only the test has.

package main

import (
	"encoding/json/v2"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// noon is the time that the authority sees on its clock.
var noon = time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)

// configure gives the unit parts of its configuration from its next start on. The others stay as they are.
func (s *stage) configure(parts map[string]any) {
	s.t.Helper()
	maps.Copy(s.document, parts)
	text, err := json.Marshal(s.document)
	if err != nil {
		s.t.Fatal(err)
	}
	name := filepath.Join(s.t.TempDir(), "configuration.json")
	if err := os.WriteFile(name, text, 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.settings["CONFIGURATION_FILE"] = name
}

// asks lets the unit ask an authority from its next start on, and returns whom it trusts then.
func (s *stage) asks(t *testing.T) *timestamp.Authorities {
	t.Helper()
	authority := timestamptest.New(t)
	authority.Change(timestamptest.Changes{Clock: func() time.Time { return noon }})
	server := httptest.NewServer(authority)
	t.Cleanup(server.Close)
	s.configure(map[string]any{"time_stamps": map[string]any{
		"authorities": []any{map[string]string{"address": server.URL}}, "certificates": string(authority.Trusted),
	}})
	trusted, err := timestamp.ParseAuthorities(authority.Trusted)
	if err != nil {
		t.Fatal(err)
	}
	return trusted
}

func TestTimeStampsComeFromOutside(t *testing.T) {
	const many = 10_000 // so many new entries do not wait
	unit := prepare(t)
	unit.run()
	unit.waitFor(3)
	unit.k13.grow(many)
	unit.waitFor(3 + many)
	until(t, "events, time stamps", func() string { return subjectsOf(unit.Report().Notices) })
	if last := unit.latest(); last.Token != nil || last.Provider != "" || last.Witnessed != 0 {
		t.Errorf("a time stamp from nobody: %+v", last)
	}
	unit.end()

	trusted := unit.asks(t)
	unit.run()
	unit.waitFor(3 + many)
	var last signed
	until(t, "127.0.0.1", func() string {
		last = unit.latest()
		return last.Provider
	})
	stamp, err := timestamp.Open(last.Token, []byte(last.Note), trusted)
	if err != nil || !stamp.Time.Equal(noon) || last.Witnessed != 0 {
		t.Errorf("%v, time %s, checkpoint %+v", err, stamp.Time, last)
	}
	if first, err := unit.getCheckpoint("3"); err != nil || first.Token != nil || first.Witnessed != 3+many {
		t.Errorf("the first checkpoint: %+v, %v", first, err)
	}
	var health struct {
		Stamped wire.Timestamp `json:"last_timestamp"`
		Epoch   uint64         `json:"last_timestamp_epoch"`
		Size    uint64         `json:"last_timestamp_size"`
	}
	err = unit.ask("k15", "health", client.Input{}, &health)
	if err != nil || !health.Stamped.Equal(noon) || health.Epoch != last.Epoch || health.Size != 3+many {
		t.Errorf("health %+v, %v", health, err)
	}
	until(t, "k13-checkpoint k13.timestamp", func() string {
		unit.k13.mu.Lock()
		defer unit.k13.mu.Unlock()
		if len(unit.k13.written) != 1 {
			return "nothing"
		}
		return unit.k13.written[0]
	})
}
