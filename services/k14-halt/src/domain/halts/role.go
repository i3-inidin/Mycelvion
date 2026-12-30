// Remembered roles: K03 allowed a person to halt something, so they can still do it while K03 is
// away (K14 LLD 3.2).

package halts

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// roleLife is how long a role is remembered without a new decision.
const roleLife = 30 * 24 * time.Hour

// Role is a permission that K03 has given.
type Role struct {
	Decision wire.ID        `json:"decision"`
	Decided  wire.Timestamp `json:"decided"`
}

// Roles is what K03 has said about the scopes that a person may halt in an area.
type Roles struct {
	Person   wire.Pseudonym `json:"person"`
	Area     wire.Area      `json:"area"`
	Decision wire.ID        `json:"decision"`
	Allowed  []Scope        `json:"allowed,omitzero"`
	Denied   []Scope        `json:"denied,omitzero"`
}

// Role returns the remembered role of a person for a scope in an area. For the scope area it covers
// that area only.
func (b *Book) Role(person wire.Pseudonym, area wire.Area, scope Scope) (Role, bool) {
	role, known := b.Roles[roleName(person, area, scope)]
	return role, known
}

// learnAll takes over what K03 has said: a denial counts as much as a permission.
func (b *Book) learnAll(at wire.Timestamp, roles Roles) {
	for _, scope := range roles.Allowed {
		b.Roles[roleName(roles.Person, roles.Area, scope)] = Role{Decision: roles.Decision, Decided: at}
	}
	for _, scope := range roles.Denied {
		delete(b.Roles, roleName(roles.Person, roles.Area, scope))
	}
}

// learn takes over the decision that allowed a person to halt something. For the scope area the role is
// only for the person's own one, so a permission for another area says nothing about it.
func (b *Book) learn(at wire.Timestamp, record *Record, cause Cause) {
	foreign := record.Scope == Area && record.Target != string(cause.Area)
	if cause.Authority != ByDecision || foreign {
		return
	}
	b.learnAll(at, Roles{
		Person: cause.Principal, Area: cause.Area, Decision: cause.Decision, Allowed: []Scope{record.Scope},
	})
}

// roleName is the name of a role in the book. No part of it can contain the separator.
func roleName(person wire.Pseudonym, area wire.Area, scope Scope) string {
	return string(person) + "/" + string(area) + "/" + string(scope)
}
