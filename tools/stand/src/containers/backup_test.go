package containers

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

func TestTheEvidenceChainIsCopiedLast(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	stand := New(units, "/stand", "test", nil)
	names, anew := stand.databases()
	last := len(names) - 1
	if slices.Index(names, chain) != last || slices.Index(names, erasures) != last-1 {
		t.Errorf("the databases are copied in this order: %s", names)
	}
	for _, needed := range []string{"k02", "k09", "k13_checkpoint", "k18", "k18_features"} {
		if !slices.Contains(names, needed) {
			t.Errorf("%s is missing among %s", needed, names)
		}
	}
	if len(anew) == 0 || slices.ContainsFunc(names, func(name string) bool { return slices.Contains(anew, name) }) {
		t.Errorf("%s begin empty, and %s come from the backup", anew, names)
	}
	left := stand.without(slices.Clone(names), checkpoints, erasures)
	if len(left) != len(names)-2 || slices.Contains(left, "k13_checkpoint") || slices.Contains(left, erasures) {
		t.Errorf("while the chain is whole, %s come from the backup", left)
	}
}

func TestADirectoryBecomesACopyOfAnother(t *testing.T) {
	source, target := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	for name, content := range map[string]string{
		filepath.Join(source, "epoch-1", "tile", "0"): "as it was", filepath.Join(target, "epoch-2", "new"): "later",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := replace(target, source); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(target, "epoch-1", "tile", "0")) //nolint:gosec // our own
	if string(text) != "as it was" {
		t.Errorf("the copy says %q, %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(target, "epoch-2")); !os.IsNotExist(err) {
		t.Errorf("what came later is still there: %v", err)
	}
}

func TestAPropertyOfAConfigurationChanges(t *testing.T) {
	directory := t.TempDir()
	place := filepath.Join(directory, "configuration", "k13-checkpoint", "configuration.json")
	if err := os.MkdirAll(filepath.Dir(place), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(place, []byte(`{"time_stamps":{"interval_minutes":5}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stand := New(&installation.Installation{}, directory, "test", nil)
	if err := stand.Configure("k13-checkpoint", "known_checkpoints", []string{"one"}); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(place) //nolint:gosec // our own
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Stamps struct {
			Interval int `json:"interval_minutes"`
		} `json:"time_stamps"`
		Known []string `json:"known_checkpoints"`
	}
	if err := json.Unmarshal(text, &document); err != nil {
		t.Fatal(err)
	}
	if document.Stamps.Interval != 5 || !slices.Equal(document.Known, []string{"one"}) {
		t.Errorf("the document is now %s", text)
	}
}

// Whoever changes one setting must not change the server of the databases or anything else with it.
func TestAChangeKeepsTheRestOfTheFile(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	stand := New(units, t.TempDir(), "test", []string{"k01-front"})
	before, err := stand.composeFile()
	if err != nil {
		t.Fatal(err)
	}
	place := stand.path("compose.json")
	if err := os.WriteFile(place, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := changed(place, func(*file) error { return nil }); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(place) //nolint:gosec // our own
	if err != nil || string(after) != string(before) {
		t.Errorf("without any change the file is another one, %v", err)
	}
}

func TestAfterSomethingBrokeOffNothingIsChecked(t *testing.T) {
	stand := New(&installation.Installation{}, t.TempDir(), "test", nil)
	if err := stand.Usable(); err != nil {
		t.Error(err)
	}
	finished, err := stand.Unfinished("a restore")
	if err != nil {
		t.Fatal(err)
	}
	if err := stand.Usable(); err == nil || !strings.Contains(err.Error(), "a restore") {
		t.Errorf("got %v", err)
	}
	if err := errors.Join(finished(), stand.Usable()); err != nil {
		t.Error(err)
	}
}
