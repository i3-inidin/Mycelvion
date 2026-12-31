// Roles that people have by their groups at the IDM (K02 LLD 3.4).

package directory

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Role is a role that somebody has in an area, such as policy-admins. The rules of K03 say what it means.
type Role struct {
	Name string
	Area wire.Area
}

// RoleOfGroup gives a role to the members of a group of an IDM.
type RoleOfGroup struct {
	Issuer, Group string
	Role          Role
}

// Roles decides which roles people have.
type Roles struct {
	groups map[[2]string][]Role
	// named are the roles that an entry gives. A group whose identifier is such a name gives nothing: at an
	// IDM that names its groups instead of identifying them, whoever may create one could take the role.
	named map[string]bool
}

// NewRoles checks the roles of groups against the areas of the installation. With a single area, a role
// does not have to name it.
func NewRoles(areas Areas, groups []RoleOfGroup) (Roles, error) {
	made := Roles{groups: map[[2]string][]Role{}, named: map[string]bool{}}
	for _, each := range groups {
		role := each.Role
		if role.Area == "" && len(areas.all) == 1 {
			role.Area = areas.all[0]
		}
		if !slices.Contains(areas.all, role.Area) {
			return Roles{}, fmt.Errorf("the role %q needs an area of the installation, not %q", role.Name, role.Area)
		}
		place := [2]string{each.Issuer, each.Group}
		made.groups[place] = append(made.groups[place], role)
		made.named[role.Name] = true
	}
	return made, nil
}

// Place is a group at an IDM. Without an issuer it is the group with this identifier at any of them.
type Place struct{ Issuer, Group string }

// Behind returns the groups at the IDMs whose members the rules recognise by a name in an area. It also
// reports whether the name is a role of the configuration, which can have nobody.
func (r Roles) Behind(name string, area wire.Area) (places []Place, role bool) {
	if !r.named[name] {
		return []Place{{Group: name}}, false
	}
	for place, given := range r.groups {
		if slices.Contains(given, Role{Name: name, Area: area}) {
			places = append(places, Place{Issuer: place[0], Group: place[1]})
		}
	}
	return places, true
}

// Of returns the roles of a person in the areas they belong to, and the groups by which rules recognise the
// person in every one of these areas: those at the IDM, and the roles that hold in all of the areas.
func (r Roles) Of(person *Person) (roles []Role, groups []string) {
	roles, groups = []Role{}, []string{}
	for _, group := range person.Groups {
		if !r.named[group] {
			groups = append(groups, group)
		}
		for _, role := range r.groups[[2]string{person.Subject.Issuer, group}] {
			if slices.Contains(person.Areas, role.Area) {
				roles = append(roles, role)
			}
		}
	}
	slices.SortFunc(roles, func(a, b Role) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Area, b.Area))
	})
	roles = slices.Compact(roles)
	areas := map[string]int{}
	for _, role := range roles {
		if areas[role.Name]++; areas[role.Name] == len(person.Areas) {
			groups = append(groups, role.Name)
		}
	}
	slices.Sort(groups)
	return roles, groups
}
