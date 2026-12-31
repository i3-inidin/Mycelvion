// Tests of the roles of people (K02 LLD 3.4).

package directory_test

import (
	"fmt"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// role returns an entry that gives a role to a group of the IDM.
func role(group, name string, area wire.Area) directory.RoleOfGroup {
	return directory.RoleOfGroup{Issuer: issuer, Group: group, Role: directory.Role{Name: name, Area: area}}
}

// decided returns the rules for an installation with some areas.
func decided(t *testing.T, areas []wire.Area, entries ...directory.RoleOfGroup) (directory.Roles, error) {
	t.Helper()
	made, err := directory.NewAreas(areas, nil)
	if err != nil {
		t.Fatal(err)
	}
	return directory.NewRoles(made, entries)
}

func TestTheRolesOfAPerson(t *testing.T) {
	works, trade, both := []wire.Area{"works"}, []wire.Area{"trade"}, []wire.Area{"trade", "works"}
	elsewhere := role("g-4", "auditors", "works")
	elsewhere.Issuer += "/2"
	roles, err := decided(t, both,
		role("g-1", "policy-admins", "works"), role("g-2", "auditors", "works"), role("g-2", "auditors", "trade"),
		role("g-3", "auditors", "works"), elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		areas            []wire.Area
		groups           []string
		expected, listed string
	}{
		"no group with a role":       {works, []string{"g-9"}, "[]", "[g-9]"},
		"a role of the only area":    {works, []string{"g-1"}, "[{policy-admins works}]", "[g-1 policy-admins]"},
		"a role of one of two areas": {both, []string{"g-1"}, "[{policy-admins works}]", "[g-1]"},
		"a role of another area":     {trade, []string{"g-1"}, "[]", "[g-1]"},
		"a role of all areas":        {both, []string{"g-2"}, "[{auditors trade} {auditors works}]", "[auditors g-2]"},
		"the same role twice":        {works, []string{"g-2", "g-3"}, "[{auditors works}]", "[auditors g-2 g-3]"},
		"somebody without an area":   {nil, []string{"g-1", "g-2"}, "[]", "[g-1 g-2]"},
		"a group of another IDM":     {works, []string{"g-4"}, "[]", "[g-4]"},
		"a group named like a role":  {works, []string{"policy-admins", "cost-admins"}, "[]", "[cost-admins]"},
	} {
		person := &directory.Person{Subject: directory.Subject{Issuer: issuer}, Areas: test.areas, Groups: test.groups}
		found, groups := roles.Of(person)
		if fmt.Sprint(found) != test.expected || fmt.Sprint(groups) != test.listed {
			t.Errorf("%s: roles %v, groups %v", name, found, groups)
		}
	}
}

func TestWhichGroupsAreBehindAName(t *testing.T) {
	roles, err := decided(t, []wire.Area{"trade", "works"},
		role("g-1", "auditors", "works"), role("g-2", "auditors", "trade"), role("g-3", "policy-admins", "works"))
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		name, expected string
		area           wire.Area
	}{
		"a role":                         {"auditors", "[{" + issuer + " g-1}] true", "works"},
		"a role that is another group's": {"auditors", "[{" + issuer + " g-2}] true", "trade"},
		"a role of another area":         {"policy-admins", "[] true", "trade"},
		"a group with a role":            {"g-1", "[{ g-1}] false", "works"},
	} {
		if places, named := roles.Behind(test.name, test.area); fmt.Sprint(places, named) != test.expected {
			t.Errorf("%s: %v %t", name, places, named)
		}
	}
}

func TestARoleHoldsInAnAreaOfTheInstallation(t *testing.T) {
	one, both := []wire.Area{"default"}, []wire.Area{"trade", "works"}
	roles, err := decided(t, one, role("g-1", "policy-admins", ""))
	if err != nil {
		t.Fatal(err)
	}
	person := &directory.Person{Subject: directory.Subject{Issuer: issuer}, Areas: one, Groups: []string{"g-1"}}
	if found, _ := roles.Of(person); fmt.Sprint(found) != "[{policy-admins default}]" {
		t.Errorf("in the only area: %v", found)
	}
	if _, err := decided(t, one, role("g-1", "policy-admins", "nowhere")); err == nil {
		t.Error("a role of an unknown area was accepted")
	}
	if _, err := decided(t, both, role("g-1", "policy-admins", "")); err == nil {
		t.Error("with two areas, a role without one was accepted")
	}
}
