package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// getCheckpoint asks for the checkpoint of a size.
func (s *stage) getCheckpoint(size string) (found signed, err error) {
	s.t.Helper()
	err = s.ask("k15", "getCheckpoint", client.Input{Path: map[string]string{"size": size}}, &found)
	return found, err
}

func TestCheckpointsOutliveTheUnit(t *testing.T) {
	const many = 10_000 // so many new entries do not wait
	unit := prepare(t)
	unit.run()
	first := unit.waitFor(3)
	unit.becomes("ready", 3)
	unit.end()
	unit.k13.grow(many)
	unit.run()
	second := unit.waitFor(3 + many)
	proof, err := unit.k13.between(1, 3, 3+many)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Contains(first, proof); err != nil {
		t.Error(err)
	}
	if found, err := unit.getCheckpoint("3"); err != nil || found.Size != 3 || found.Root != first.Root {
		t.Errorf("the first checkpoint: %+v, %v", found, err)
	}
	if _, err := unit.getCheckpoint("4"); codeOf(err) != "k13.invalid.not_found" {
		t.Errorf("a size that was not signed: %v", err)
	}
	if _, err := unit.getCheckpoint("99999999999999999999"); codeOf(err) != "k13.invalid.request" {
		t.Errorf("a size that no tree has: %v", err)
	}
}

func TestTheRegisterAnswersWithoutAnybodyElse(t *testing.T) {
	unit := prepare(t)
	unit.kernel.Vault.Fail("halted.provider")
	unit.run()
	unit.becomes("delayed", 0)
	if last := unit.latest(); last.Size != 0 {
		t.Errorf("a checkpoint without K18: %+v", last)
	}
	unit.kernel.Vault.Fail("")
	unit.waitFor(3)
	unit.end()
	unit.settings["K13_ADDRESS"] = "https://" + nobody
	unit.run()
	unit.waitFor(3)
	unit.becomes("delayed", 3)
	until(t, "events, checkpoints, time stamps", func() string { return subjectsOf(unit.Report().Notices) })
}

// subjectsOf returns what the administrator hears of.
func subjectsOf(notices []string) string {
	subjects := make([]string, len(notices))
	for index, notice := range notices {
		subjects[index], _, _ = strings.Cut(notice, ":")
	}
	return strings.Join(subjects, ", ")
}

func TestAStrangerIsRefusedWithATrace(t *testing.T) {
	unit := prepare(t)
	unit.run()
	if err := unit.ask("k05", "health", client.Input{}, nil); codeOf(err) != "k13.forbidden.edge" {
		t.Errorf("health for K05: %v", err)
	}
	unit.k13.mu.Lock()
	defer unit.k13.mu.Unlock()
	if !slices.Equal(unit.k13.written, []string{"k13-checkpoint system.refused"}) {
		t.Errorf("written: %q", unit.k13.written)
	}
}
