package pilot

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	first = time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	last  = time.Date(2026, 4, 30, 18, 0, 0, 0, time.UTC)
)

// trial returns a pilot that fits.
func trial() Setting {
	return Setting{Enabled: true, Groups: []string{"b", "a", "b"}, Start: wire.At(first), End: wire.At(last)}
}

func TestASettingIsCheckedAndPutInOrder(t *testing.T) {
	kept, err := trial().Check()
	if err != nil || !slices.Equal(kept.Groups, []string{"a", "b"}) {
		t.Errorf("kept %+v, %v", kept, err)
	}
	if off, err := (Setting{}).Check(); err != nil || off.Enabled {
		t.Errorf("off: %+v, %v", off, err)
	}
	for name, spoil := range map[string]func(*Setting){
		"off with groups and dates": func(s *Setting) { s.Enabled = false },
		"without groups":            func(s *Setting) { s.Groups = nil },
		"without a start":           func(s *Setting) { s.Start = wire.Timestamp{} },
		"without an end":            func(s *Setting) { s.End = wire.Timestamp{} },
		"an end before the start":   func(s *Setting) { s.Start, s.End = s.End, s.Start },
		"an end at the start":       func(s *Setting) { s.End = s.Start },
	} {
		setting := trial()
		spoil(&setting)
		if _, err := setting.Check(); !errors.Is(err, ErrUnfit) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Nothing ends a pilot but somebody who does it.
func TestAPilotGoesThroughItsStates(t *testing.T) {
	for _, each := range []struct {
		at    time.Time
		state State
	}{
		{first.Add(-time.Second), Planned}, {first, Running}, {last.Add(-time.Second), Running}, {last, Over},
		{last.AddDate(1, 0, 0), Over},
	} {
		if found := trial().At(each.at); found.State != each.state || !found.Enabled {
			t.Errorf("at %s: %+v", each.at, found)
		}
	}
	if found := (Setting{}).At(first); found.State != Off {
		t.Errorf("without a pilot: %+v", found)
	}
}

func TestAChangeHasAName(t *testing.T) {
	kept, longer := trial(), trial()
	longer.End = wire.At(last.AddDate(0, 1, 0))
	for _, each := range []struct {
		before, after Setting
		change        Change
	}{
		{Setting{}, kept, Enabled}, {kept, kept, Same}, {kept, longer, Changed}, {longer, Setting{}, Disabled},
		{Setting{}, Setting{}, Same},
	} {
		if found := each.after.From(each.before); found != each.change {
			t.Errorf("from %+v to %+v: %q instead of %q", each.before, each.after, found, each.change)
		}
	}
}
