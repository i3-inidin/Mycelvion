// Tests of what a program that is not ours gets from its companion.

package containers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

func TestAProgramFindsItsDatabaseAtItsCompanion(t *testing.T) {
	content := composed(t, func(units *installation.Installation) {
		units.Units = append(units.Units, installation.Unit{Name: "k05-cache", Workload: "k05-cache",
			Database: true, Keeper: "k05-cache",
			Program: &installation.Program{
				Image: "cache:1.0", User: "1000:1000", Port: 6000, Health: "/", Memory: 64,
				Arguments: []string{"serve"}, Environment: map[string]string{"LEVEL": "warn"},
				Prepares: &installation.Preparation{Image: "tools:1.0", Commands: [][]string{{"/bin/setup"}}},
			}})
	})
	companion, program := content.Services["k05-cache"], content.Services["k05-cache-program"]
	hasSettings(t, companion, map[string]string{
		"MYCELVION_K05_DATABASE_ADDRESS":        "k18-database:5432",
		"MYCELVION_K05_DATABASE_NAME":           "k05_cache",
		"MYCELVION_K05_PROGRAM_DATABASE_LISTEN": "companion:5432",
	})
	password := volume{Type: "bind", Source: "/stand/database/k05-cache", Target: "/run/database", ReadOnly: true}
	if !slices.Contains(companion.Volumes, password) || len(program.Volumes) != 0 || len(program.Environment) != 1 {
		t.Errorf("the companion sees %+v, the program %+v", companion.Volumes, program)
	}
	tables := content.Services["k05-cache-preparing"]
	_, near := tables.Networks["k05-cache"]
	if tables.Image != "tools:1.0" || !near || len(tables.Networks) != 1 || len(tables.Profiles) != 1 {
		t.Errorf("the tables are made by %+v", tables)
	}
	if len(tables.Command)+len(tables.Environment)+len(tables.Volumes) != 0 || tables.User != program.User {
		t.Errorf("who makes the tables has more than its place: %+v", tables)
	}
}

func TestAnOperatorFillsTheDirectoryOfAUnit(t *testing.T) {
	directory := t.TempDir()
	units := &installation.Installation{Units: []installation.Unit{{
		Name: "k09-files", Workload: "k09-files", Volumes: []installation.Volume{{Setting: "FILES_DIR"}},
	}}}
	stand := New(units, directory, "test", nil)
	if err := stand.Give("k09-files", "FILES_DIR", "rules/trips.txt", []byte("Trips are free.")); err != nil {
		t.Fatal(err)
	}
	place := filepath.Join(directory, "data", "k09-files", "files_dir", "rules", "trips.txt")
	if text, err := os.ReadFile(place); err != nil || string(text) != "Trips are free." { //nolint:gosec // our own
		t.Errorf("the unit finds %q, %v", text, err)
	}
	if err := stand.Give("k09-files", "LOG_DIR", "trips.txt", nil); err == nil {
		t.Error("a file is in a directory that the unit does not have")
	}
}
