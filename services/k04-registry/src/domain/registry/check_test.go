package registry_test

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

func TestWhichAdmissionCounts(t *testing.T) {
	now := time.Date(2026, 12, 30, 23, 59, 30, 0, time.UTC)
	today, before := registry.DayOf(now), registry.DayOf(now.AddDate(0, 0, -1))
	later := registry.DayOf(now.AddDate(0, 0, 1))
	match := func(id wire.ID, state registry.AdmissionState, until registry.Day) registry.Match {
		area := wire.Area("works")
		if id == "common" {
			area = registry.Installation
		}
		return registry.Match{
			Check: registry.Check{Admission: id, State: state, Limits: &limits.Limits{}}, Area: area, Until: until,
		}
	}
	for name, one := range map[string]struct {
		matches []registry.Match
		state   registry.AdmissionState
		id      wire.ID
		seconds int
	}{
		"nobody knows it": {nil, registry.None, "", 60},
		"the area has its own": {[]registry.Match{
			match("common", registry.Admitted, later), match("own", registry.Admitted, later),
		}, registry.Admitted, "own", 60},
		"the common one is suspended": {[]registry.Match{
			match("own", registry.Admitted, later), match("common", registry.Suspended, later),
		}, registry.Suspended, "common", 60},
		"its own one is revalidated": {[]registry.Match{
			match("common", registry.Admitted, later), match("own", registry.Revalidation, later),
		}, registry.Revalidation, "own", 60},
		"half a minute is left": {[]registry.Match{
			match("own", registry.Admitted, today),
		}, registry.Admitted, "own", 30},
		"the last day is over": {[]registry.Match{
			match("own", registry.Admitted, before),
		}, registry.Expired, "own", 60},
		"nobody has decided in time": {[]registry.Match{
			match("own", registry.Proposed, before),
		}, registry.Expired, "own", 60},
		"only one of them is over": {[]registry.Match{
			match("own", registry.Suspended, before), match("common", registry.Admitted, today),
		}, registry.Admitted, "common", 30},
		"none is in force": {[]registry.Match{
			match("own", registry.Proposed, later), match("common", registry.Revoked, later),
		}, registry.Proposed, "own", 60},
	} {
		found := registry.Answer(one.matches, now)
		if found.State != one.state || found.Admission != one.id || found.MaxAge != one.seconds {
			t.Errorf("%s: %+v", name, found)
		}
		if found.Admitted != (one.state == registry.Admitted) || (found.Limits != nil) != found.Admitted {
			t.Errorf("%s: admitted %v with the limits %v", name, found.Admitted, found.Limits)
		}
	}
}

// onlyMatches keeps the registry of a check. Whatever else a check wants from it ends the test.
type onlyMatches struct {
	registry.Records
	asked int
}

// Matches implements registry.Records.
func (o *onlyMatches) Matches(context.Context, registry.Question) ([]registry.Match, error) {
	o.asked++
	return nil, nil
}

// Every step of an agent waits for this answer, so a check has one question to the database and none to
// another component (K04 LLD 7).
func TestACheckHasOneQuestion(t *testing.T) {
	records := &onlyMatches{}
	found, err := registry.New(nil, nil, records, registry.Kinds()).Check(t.Context(), registry.Question{
		Kind: registry.Model, Subject: "large-3", Area: "works",
	})
	if err != nil || found.State != registry.None || records.asked != 1 {
		t.Errorf("answer %+v, %v after %d questions", found, err, records.asked)
	}
}
