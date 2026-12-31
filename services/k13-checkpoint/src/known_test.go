// The whole unit after a restore of log and register from the same backup.

package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"net/http"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

// keeps returns an answer as somebody keeps it outside of the installation.
func (s *stage) keeps(which string) jsontext.Value {
	s.t.Helper()
	status, text := s.read(which)
	if status != http.StatusOK {
		s.t.Fatalf("%s: status %d, %s", which, status, text)
	}
	return text
}

// asksNobody lets the unit get no time stamp from its next start on. It still knows whom it trusts.
func (s *stage) asksNobody() {
	s.t.Helper()
	stamps, set := s.document["time_stamps"].(map[string]any)
	if !set {
		s.t.Fatal("the unit has no authority")
	}
	stamps["authorities"] = []any{map[string]string{"address": "http://" + nobody}}
	s.configure(nil)
}

func TestWhatWasKeptOutsideShowsALoss(t *testing.T) {
	const many = 10_000 // so many new entries do not wait
	unit := prepare(t)
	unit.asks(t)
	unit.run()
	until(t, "127.0.0.1", func() string { return unit.latest().Provider })
	stamped := unit.keeps("latest?stamped=true")
	unit.k13.grow(many)
	unit.waitFor(3 + many)
	last := unit.keeps("latest")
	unit.end()

	backup := testonly.New(rfc6962.DefaultHasher)
	backup.AppendData([]byte("0"), []byte("1"))
	whole := unit.k13.swap(backup)
	maps.Copy(unit.settings, storetest.Settings(t, unit.kernel.Installation))
	unit.configure(map[string]any{"known_checkpoints": []jsontext.Value{last, stamped}})
	unit.asksNobody()
	unit.kernel.Vault.Fail("halted.provider")
	unit.run()
	for _, which := range []string{"latest", "latest?stamped=true", "3"} {
		if status, text := unit.read(which); status != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d, %s although nobody has checked it", which, status, text)
		}
	}
	unit.kernel.Vault.Fail("")
	unit.becomes("halted", 3+many)
	if found := unit.latest(); found.Size != 3+many {
		t.Errorf("the last checkpoint is %+v", found)
	}
	var before, after signed
	errBefore, errAfter := json.Unmarshal(stamped, &before), json.Unmarshal(unit.keeps("latest?stamped=true"), &after)
	if errBefore != nil || errAfter != nil || after.Size != 3 || after.Note != before.Note ||
		after.Provider != "127.0.0.1" || string(after.Token) != string(before.Token) {
		t.Errorf("the last one with a time stamp was %+v, %v, and is %+v, %v", before, errBefore, after, errAfter)
	}

	unit.k13.swap(whole)
	unit.becomes("ready", 3+many)
}

func TestWithoutATimeStampNoneIsShown(t *testing.T) {
	unit := prepare(t)
	unit.run()
	unit.waitFor(3)
	if status, text := unit.read("latest?stamped=true"); status != http.StatusNotFound {
		t.Errorf("status %d, %s", status, text)
	}
	if status, text := unit.read("latest?stamped=perhaps"); status != http.StatusBadRequest {
		t.Errorf("status %d, %s", status, text)
	}
	if status, text := unit.read("latest?stamped=false"); status != http.StatusOK {
		t.Errorf("status %d, %s", status, text)
	}
}
