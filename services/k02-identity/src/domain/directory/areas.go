// What the groups of the IDM decide: the areas of people (K02 LLD 3.3, ADR-0024), and who may come in
// with a first sign-in (6.2).

package directory

import (
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// AreaOfGroup makes the members of a group of an IDM members of an area.
type AreaOfGroup struct {
	Issuer, Group string
	Area          wire.Area
}

// Areas decides to which areas people belong. With one area everybody belongs to it. With several,
// which only strict partitions need, the groups of a person decide, and somebody without such a
// group belongs to none.
type Areas struct {
	all    []wire.Area
	groups map[[2]string]wire.Area
}

// NewAreas checks the areas of an installation and the groups that lead to them.
func NewAreas(all []wire.Area, groups []AreaOfGroup) (Areas, error) {
	if len(all) == 0 {
		return Areas{}, errors.New("an installation has at least one area")
	}
	made := Areas{all: slices.Sorted(slices.Values(all)), groups: map[[2]string]wire.Area{}}
	for _, each := range groups {
		if !slices.Contains(all, each.Area) {
			return Areas{}, fmt.Errorf("a group leads to the area %q, which does not exist", each.Area)
		}
		place := [2]string{each.Issuer, each.Group}
		if other, twice := made.groups[place]; twice {
			return Areas{}, fmt.Errorf("a group leads to two areas, %q and %q", other, each.Area)
		}
		made.groups[place] = each.Area
	}
	return made, nil
}

// Of returns the areas of a person of an IDM with the given groups, in alphabetical order.
func (a Areas) Of(issuer string, groups []string) []wire.Area {
	if len(a.all) == 1 {
		return slices.Clone(a.all)
	}
	found := []wire.Area{}
	for _, group := range groups {
		if area, leads := a.groups[[2]string{issuer, group}]; leads {
			found = append(found, area)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// Allowed has the groups of each issuer whose members come in with their first sign-in. Without any,
// a sign-in brings nobody new.
type Allowed map[string][]string

// includes reports whether one of the groups of a person at an IDM is allowed.
func (a Allowed) includes(issuer string, groups []string) bool {
	return slices.ContainsFunc(groups, func(group string) bool { return slices.Contains(a[issuer], group) })
}
