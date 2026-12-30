package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// patience is longer than any of the times in which K14 has to do something.
const patience = 40 * time.Second

// becomes waits until the halts in force have these effects.
func (i *installation) becomes(effects ...string) {
	i.Helper()
	var last []string
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if last = i.stops(); slices.Equal(last, effects) {
			return
		}
	}
	i.Fatalf("the halts in force stop %v, expected %v", last, effects)
}

// reports waits until the health report has these notices for an administrator, besides the one about
// the missing transport.
func (i *installation) reports(notices ...string) {
	i.Helper()
	var last []string
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		last = slices.DeleteFunc(i.unit.Report().Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "events:")
		})
		if slices.EqualFunc(last, notices, strings.HasPrefix) {
			return
		}
	}
	i.Fatalf("the health report says %q, expected %q", last, notices)
}

// Without K13 everything stops, without K18 only what acts. Everybody can see why, and both halts end by
// themselves when the components are back.
func TestMissingKernel(t *testing.T) {
	i := newInstallation(t, map[string]string{"KEYS_SILENCE": "15s"})
	i.kernel.Chain.Fail("halted.provider")
	i.kernel.Vault.Fail("halted.provider")
	i.becomes(halt.Stop, halt.ReadOnly)
	i.reports("evidence chain: k13: it says", "keys: k18: it says")
	var found []halts.Halt
	if code := i.ask(anna, "listHalts", "", nil, &found); code != "" || len(found) != 2 ||
		found[0].Reason.Code != halts.KeysUnavailable || found[1].Reason.Code != halts.EvidenceMissing {
		t.Errorf("list %+v, %s", found, code)
	}
	i.kernel.Chain.Fail("")
	i.kernel.Vault.Fail("")
	i.becomes(halt.ReadOnly, halt.ReadOnly)
	i.reports("evidence chain: no heartbeat of k13")
}
