package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// patience is longer than any of the times in which K14 has to do something.
const patience = 40 * time.Second

// eventually waits until something holds. The function also returns what a failure has to show.
func (i *installation) eventually(what string, holds func() (bool, any)) {
	i.Helper()
	var last any
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		done := false
		if done, last = holds(); done {
			return
		}
	}
	i.Fatalf("not within %s: %s; it is %q", patience, what, last)
}

// becomes waits until the halts in force have these effects.
func (i *installation) becomes(effects ...string) {
	i.Helper()
	i.eventually(fmt.Sprintf("halts with the effects %v", effects), func() (bool, any) {
		now := i.stops()
		return slices.Equal(now, effects), now
	})
}

// reports waits until the health report has notices for an administrator that begin with these words,
// and no others about the same things.
func (i *installation) reports(about []string, notices ...string) {
	i.Helper()
	i.eventually(fmt.Sprintf("notices %q", notices), func() (bool, any) {
		now := slices.DeleteFunc(i.unit.Report().Notices, func(notice string) bool {
			name, _, _ := strings.Cut(notice, ":")
			return !slices.Contains(about, name)
		})
		return slices.EqualFunc(now, notices, strings.HasPrefix), now
	})
}

// Without K13 everything stops, without K18 only what acts. Everybody can see why, and both halts end by
// themselves when the components are back.
func TestMissingKernel(t *testing.T) {
	i := newInstallation(t, map[string]string{"KEYS_SILENCE": "15s"})
	i.kernel.Chain.Fail("halted.provider")
	i.kernel.Vault.Fail("halted.provider")
	i.becomes(halt.Stop, halt.ReadOnly)
	kernel := []string{"evidence chain", "keys"}
	i.reports(kernel, "evidence chain: k13: it says", "keys: k18: it says")
	var found []halts.Halt
	if code := i.ask(anna, "listHalts", "", nil, &found); code != "" || len(found) != 2 ||
		found[0].Reason.Code != halts.KeysUnavailable || found[1].Reason.Code != halts.EvidenceMissing {
		t.Errorf("list %+v, %s", found, code)
	}
	i.kernel.Chain.Fail("")
	i.kernel.Vault.Fail("")
	i.becomes(halt.ReadOnly, halt.ReadOnly)
	i.reports(kernel, "evidence chain: no heartbeat of k13")
}
