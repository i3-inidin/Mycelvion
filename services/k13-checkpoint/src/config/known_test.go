// Checkpoints that were kept outside of the installation.

package config

import (
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const note = "mycelvion/test\n7\n"

// kept returns a checkpoint as k13-checkpoint shows it, with a time stamp by an authority.
func kept(t *testing.T, by *timestamptest.Authority) chosen {
	t.Helper()
	query, err := timestamp.NewQuery([]byte(note))
	if err != nil {
		t.Fatal(err)
	}
	question, err := query.Question()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := by.Answer(question)
	if err != nil {
		t.Fatal(err)
	}
	trusted, err := timestamp.ParseAuthorities(by.Trusted)
	if err != nil {
		t.Fatal(err)
	}
	stamp, err := query.Read(answer, trusted)
	if err != nil {
		t.Fatal(err)
	}
	return chosen{
		"note": note, "epoch": 1, "size": 7, "root": wire.SHA256([]byte("root")), "created": "2026-12-30T12:00:00.000Z",
		"timestamp_token": stamp.Token, "timestamp_provider": "stamps.example",
	}
}

// with returns a copy of a checkpoint in which members are other ones; those that are nil are gone.
func with(whole, others chosen) chosen {
	changed := maps.Clone(whole)
	for member, value := range others {
		if value == nil {
			delete(changed, member)
		} else {
			changed[member] = value
		}
	}
	return changed
}

// parseKnown reads a configuration with checkpoints from outside. The authority counts for time stamps.
func parseKnown(t *testing.T, authority *timestamptest.Authority, checkpoints ...chosen) (Configuration, error) {
	t.Helper()
	return Parse(written(t, chosen{"known_checkpoints": checkpoints, "time_stamps": chosen{
		"authorities": plain("http://stamps.example"), "certificates": string(authority.Trusted),
	}}))
}

func TestCheckpointsAreKnownFromOutside(t *testing.T) {
	noon := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	authority := timestamptest.New(t)
	authority.Change(timestamptest.Changes{Clock: func() time.Time { return noon }})
	stamped := kept(t, authority)
	made, err := parseKnown(t, authority, stamped, with(stamped, chosen{
		"timestamp_token": nil, "timestamp_provider": nil, "size": 9, "witnessed_by": 12,
	}))
	if err != nil || len(made.Known) != 2 {
		t.Fatalf("%+v, %v", made, err)
	}
	first, second := made.Known[0], made.Known[1]
	if first.Epoch != 1 || first.Size != 7 || first.Root != wire.SHA256([]byte("root")) || string(first.Note) != note ||
		!first.Created.Equal(noon) || first.Provider != "stamps.example" || !first.Stamped.Equal(noon) {
		t.Errorf("with a time stamp: %+v", first)
	}
	if second.Size != 9 || second.Token != nil || second.Provider != "" || !second.Stamped.IsZero() {
		t.Errorf("without a time stamp: %+v", second)
	}
}

func TestAWrongCheckpointFromOutsideEndsTheStart(t *testing.T) {
	authority := timestamptest.New(t)
	right := kept(t, authority)
	for name, wrong := range map[string][]chosen{
		"none":                      {},
		"three":                     {right, right, right},
		"no note":                   {with(right, chosen{"note": nil})},
		"no root":                   {with(right, chosen{"root": nil})},
		"a time stamp from nobody":  {with(right, chosen{"timestamp_provider": nil})},
		"a provider without a word": {with(right, chosen{"timestamp_token": nil})},
		"a time stamp over another": {with(right, chosen{"note": note + "\n"})},
		"a time stamp by a stranger": {
			with(right, chosen{"timestamp_token": kept(t, timestamptest.New(t))["timestamp_token"]}),
		},
	} {
		if made, err := parseKnown(t, authority, wrong...); err == nil {
			t.Errorf("%s: %+v", name, made.Known)
		}
	}
	if made, err := Parse(written(t, chosen{"known_checkpoints": []chosen{right}})); err == nil {
		t.Errorf("without certificates: %+v", made.Known)
	}
}
