// Tests of the rights that sources name (K09 LLD 3.2).

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// noted has the fields of w.rights.
type noted struct {
	Original  wire.ID        `json:"original"`
	Version   int            `json:"rights_version"`
	Stale     bool           `json:"stale"`
	Readers   wire.Hash      `json:"readers_hash"`
	Confirmed wire.Timestamp `json:"confirmed"`
}

// at returns rights as they were read at a time.
func at(taken time.Time, named map[string]any) map[string]any {
	named["taken_at"] = wire.At(taken)
	return named
}

// changeRights reports rights of the document without its content.
func (s *stage) changeRights(named map[string]any) (ingest.Applied, *problem.Problem) {
	s.t.Helper()
	var applied ingest.Applied
	path := map[string]string{"source": string(s.source.ID), "external_id": document}
	_, refused := s.call(connector, "updateRights", client.Input{Path: path, Body: named}, &applied)
	return applied, refused
}

func TestRightsFollowTheSource(t *testing.T) {
	stage := start(t, wish{})
	now := time.Now().Add(-time.Hour)
	taken := stage.must("Trips are free.", map[string]any{"rights": at(now, rights([]string{"staff"}, "u-1"))})
	stale := map[string]any{"mode": knowledge.TakenOver, "stale": true}
	staff, nobody := []string{"staff"}, []string{}
	for _, change := range []struct {
		name    string
		minute  time.Duration
		rights  map[string]any
		version int
		groups  []string
		unknown int
	}{
		{"the same in another order", 1, rights([]string{"staff", "staff"}, "u-1"), 1, staff, 0},
		{"a revocation", 3, stale, 2, nobody, 0},
		// Read before the revocation was known, so they could be the old ones.
		{"late rights", 2, rights(staff, "u-1"), 2, nobody, 0},
		{"the new rights", 4, rights([]string{"sales"}, "u-1", "u-9"), 3, []string{"sales"}, 1},
	} {
		change.rights = at(now.Add(change.minute*time.Minute), change.rights)
		applied, refused := stage.changeRights(change.rights)
		if refused != nil {
			t.Fatalf("%s: %s, %s", change.name, refused.Code, refused.Detail)
		}
		_, _, stored := stage.stored()
		if applied.Version != change.version || applied.Unknown != change.unknown || stored.Version != change.version {
			t.Errorf("%s: applied %+v, stored %+v", change.name, applied, stored)
		}
		if !slices.Equal(stored.Groups, change.groups) {
			t.Errorf("%s: readers %v", change.name, stored.Groups)
		}
	}
	object, _, _ := stage.stored()
	if object.Confirmed.Before(now.Add(3*time.Minute)) || object.Revision != 1 || object.Evidence != taken.Evidence {
		t.Errorf("object %+v", object)
	}
	var versions []int
	for _, entry := range stage.Chain.Entries("w.rights") {
		fields := decode[noted](t, entry.Fields)
		versions = append(versions, fields.Version)
		if fields.Original != taken.Object || fields.Stale != (fields.Version == 2) {
			t.Errorf("entry %+v", fields)
		}
	}
	if !slices.Equal(versions, []int{1, 2, 3}) {
		t.Errorf("versions %v are proven", versions)
	}
}

func TestRightsFromTheFutureCountAsNow(t *testing.T) {
	stage := start(t, wish{})
	stage.must("Trips are free.", map[string]any{
		"rights": at(time.Now().Add(24*time.Hour), rights([]string{"staff"})),
	})
	if object, _, _ := stage.stored(); object.Confirmed.After(time.Now()) {
		t.Errorf("confirmed %s", object.Confirmed)
	}
}

func TestAMappedSourceDecidesByItself(t *testing.T) {
	stage := start(t, wish{source: func(source *knowledge.Source) {
		source.Mode, source.Mapping = knowledge.Mapped, map[string][]string{"*": {"staff"}}
		source.MappingVersion = 5
	}})
	if taken := stage.must("Trips are free.", nil); taken.Rights != 5 {
		t.Errorf("taken %+v", taken)
	}
	if applied, refused := stage.changeRights(map[string]any{"mode": knowledge.Mapped}); applied.Version != 5 {
		t.Errorf("applied %+v, %+v", applied, refused)
	}
	for _, named := range []map[string]any{
		{"mode": knowledge.Mapped, "groups": []string{"staff"}}, {"mode": knowledge.Mapped, "stale": true},
		{"mode": knowledge.Mapped, "organisation_wide": true}, {"mode": knowledge.TakenOver},
	} {
		if _, refused := stage.changeRights(named); refused == nil || refused.Code != "k09.invalid.request" {
			t.Errorf("%v is answered with %+v", named, refused)
		}
	}
	if entries := stage.Chain.Entries("w.rights"); len(entries) != 0 {
		t.Errorf("entries %+v", entries)
	}
}

func TestWhatIsOpenToAllIsForTheGroupOfTheOrganisation(t *testing.T) {
	for group, readers := range map[string][]string{"": {"staff"}, "everybody": {"everybody", "staff"}} {
		stage := start(t, wish{source: func(source *knowledge.Source) { source.OrganisationGroup = group }})
		open := rights([]string{"staff"})
		open["organisation_wide"], open["owner"] = true, "u-1"
		stage.must("Trips are free.", map[string]any{"rights": open})
		if _, _, stored := stage.stored(); !slices.Equal(stored.Groups, readers) || stored.Owner != clerk {
			t.Errorf("readers %+v with the group %q", stored, group)
		}
	}
}

func TestRightsOfAnUnknownItem(t *testing.T) {
	stage := start(t, wish{})
	if _, refused := stage.changeRights(rights(nil)); refused == nil || refused.Code != "k09.invalid.not_found" {
		t.Errorf("answered with %+v", refused)
	}
}
