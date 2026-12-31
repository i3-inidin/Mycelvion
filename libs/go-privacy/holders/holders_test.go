// Tests of the registry: what the contract says, and mistakes in it.

package holders

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

func TestTheRegistryHasTheHoldersOfStageOne(t *testing.T) {
	var components []string
	for _, each := range All() {
		components = append(components, each.Component)
	}
	for _, wanted := range []string{"k01", "k02", "k05", "k09", "k12", "k13", "k16"} {
		if !slices.Contains(components, wanted) {
			t.Errorf("%s keeps personal data and is not in the registry", wanted)
		}
	}
	if slices.Contains(components, "k18") {
		t.Error("k18 keeps keys only; k17 asks it itself")
	}
}

func TestAHolderIsFoundByItsUnits(t *testing.T) {
	for _, workload := range []string{"k16", "k16-budget"} {
		found, known := Find(workload)
		if !known || found.Component != "k16" || found.Export == nil || found.Export.Operation != "exportUsage" {
			t.Errorf("%s: %+v, %t", workload, found, known)
		}
	}
	if _, known := Find("k14-halt"); known {
		t.Error("k14 is a holder")
	}
}

func TestOnlyTheDirectoryIsAskedFirst(t *testing.T) {
	for _, each := range All() {
		if each.First != (each.Component == "k02") {
			t.Errorf("%s is asked first: %t", each.Component, each.First)
		}
	}
}

func TestTheChainHasARingForEveryYear(t *testing.T) {
	chain, _ := Find("k13")
	if len(chain.Rings) != 1 || chain.Rings[0] != (Ring{"k13.person", PerYearAndClass}) {
		t.Errorf("rings of k13: %+v", chain.Rings)
	}
}

func TestWhoIsNotAsked(t *testing.T) {
	ends := map[string]time.Duration{}
	for _, each := range NotAsked() {
		ends[each.Component] = time.Duration(each.EndsAfter)
		if _, asked := Find(each.Component); asked {
			t.Errorf("%s is asked and not asked", each.Component)
		}
	}
	if !maps.Equal(ends, map[string]time.Duration{"k17": 0, "k18": 0, "k19": 24 * time.Hour}) {
		t.Errorf("not asked, with the time after which their data goes: %v", ends)
	}
}

func TestAMistakeInTheRegistryIsFound(t *testing.T) {
	const texts = `"holds": "x", "access": "x", "erasure": "x"`
	const holder = `{"component": "k01", ` + texts + `}`
	for name, entries := range map[string]string{
		"nobody":            ``,
		"no component":      `{"component": "k1", ` + texts + `}`,
		"twice":             holder + `, ` + holder,
		"no text":           `{"component": "k01", "holds": "x", "access": "x"}`,
		"export of nothing": `{"component": "k01", ` + texts + `, "export": {"contract": "k01.api.v1"}}`,
		"keys of another one": `{"component": "k01", ` + texts +
			`, "rings": [{"purpose": "k02.order", "per": "person"}]}`,
		"rings per day":        `{"component": "k01", ` + texts + `, "rings": [{"purpose": "k01.x", "per": "day"}]}`,
		"asked and not asked":  holder + `], "not_asked": [{"component": "k01", "holds": "x", "reason": "x"}`,
		"not asked, no reason": holder + `], "not_asked": [{"component": "k19", "holds": "x"}`,
		"gone after a month": holder +
			`], "not_asked": [{"component": "k19", "holds": "x", "reason": "x", "ends_after": "P1M"}`,
	} {
		if found, err := read(fmt.Appendf(nil, `{"content": {"holders": [%s]}}`, entries)); err == nil {
			t.Errorf("%s: read as %+v", name, found)
		}
	}
	if _, err := read([]byte("no JSON")); err == nil {
		t.Error("a text that is no JSON was read")
	}
}
