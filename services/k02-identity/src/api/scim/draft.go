// What a request says about a person. A whole resource and a PATCH go the same way: both give values to
// attributes, one after the other, and nothing is written before all of them fit (RFC 7644, 3.5).

package scim

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// The operations of a PATCH, in lower case.
const (
	add     = "add"
	replace = "replace"
	remove  = "remove"
)

// nothing takes a value away.
var nothing = jsontext.Value("null")

// change is one operation of a PATCH.
type change struct {
	Op    string         `json:"op"`
	Path  string         `json:"path"`
	Value jsontext.Value `json:"value"`
}

// draft is a person in the middle of a request.
type draft struct {
	directory.Profile

	// subject is the externalId. Once it is there it stays.
	subject string
}

// whole reads a complete resource. A person without active is active.
func (d *draft) whole(body jsontext.Value) error {
	d.Profile = directory.Profile{Active: new(true)}
	if err := d.members(add, body); err != nil {
		return err
	}
	if d.subject == "" {
		return &Fault{invalidValue, "externalId is missing; it is the identifier that a sign-in brings"}
	}
	if d.Names.User == "" {
		return &Fault{invalidValue, "userName is missing"}
	}
	return nil
}

// apply carries out an operation of a PATCH.
func (d *draft) apply(each change) error {
	op := strings.ToLower(each.Op)
	switch {
	case op != add && op != replace && op != remove:
		return &Fault{invalidSyntax, "op is neither add nor replace nor remove"}
	case op == remove && each.Path == "":
		return &Fault{noTarget, "remove has no path"}
	case op == remove:
		each.Value = nothing
	case len(each.Value) == 0:
		return &Fault{invalidSyntax, op + " has no value"}
	}
	if each.Path == "" {
		return d.members(op, each.Value)
	}
	at, err := parsePath(each.Path)
	if err != nil {
		return err
	}
	return d.set(op, at, each.Value)
}

// members gives values to all attributes in an object. Their names can be paths, because some IDMs
// write them in this way.
func (d *draft) members(op string, value jsontext.Value) error {
	said, err := object(value)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(said)) {
		at, err := parsePath(name)
		if err != nil {
			return err
		}
		if err := d.set(op, at, said[name]); err != nil {
			return err
		}
	}
	return nil
}

// set gives a value to an attribute or takes it away. K02 ignores what it does not keep.
func (d *draft) set(op string, at path, value jsontext.Value) error {
	none := unassigned(value)
	if none && op == add {
		return nil
	}
	if none {
		value = nothing
	}
	switch at.attribute {
	case "externalid":
		return d.setSubject(value)
	case "username":
		return d.setUser(value)
	case "displayname":
		return d.setDisplay(value)
	case "active":
		return d.setActive(value)
	case "emails":
		return d.setAddress(op, at, value)
	case "manager":
		return d.setManager(at, value)
	case strings.ToLower(enterpriseSchema):
		if none {
			return d.setManager(at, value)
		}
		return d.members(op, value)
	case strings.ToLower(userSchema):
		return d.members(op, value)
	}
	return nil
}

// setSubject takes the externalId of a new person. Afterwards another one would be another person
// (K02 LLD 3.1).
func (d *draft) setSubject(value jsontext.Value) error {
	said, err := text("externalId", value)
	if err != nil {
		return err
	}
	if d.subject != "" && said != d.subject {
		return &Fault{mutability, "externalId never changes; another one is another person"}
	}
	d.subject = said
	return nil
}

// setUser takes the user name, which everybody has.
func (d *draft) setUser(value jsontext.Value) error {
	said, err := text("userName", value)
	if err != nil {
		return err
	}
	if said == "" {
		return &Fault{mutability, "userName cannot be removed"}
	}
	d.Names.User = said
	return nil
}

// setDisplay takes the name that others see.
func (d *draft) setDisplay(value jsontext.Value) (err error) {
	d.Names.Display, err = text("displayName", value)
	return err
}

// setActive takes whether the person may use the platform. Without a value nobody could say.
func (d *draft) setActive(value jsontext.Value) error {
	if unassigned(value) {
		return &Fault{mutability, "active cannot be removed"}
	}
	active, err := truth("active", value)
	d.Active = &active
	return err
}

// setManager takes the reference to the manager, but not what else a request says about them.
func (d *draft) setManager(at path, value jsontext.Value) (err error) {
	if at.part == "" || at.part == "value" {
		d.Manager, err = reference("manager", value)
	}
	return err
}

// setAddress takes the one e-mail address that K02 keeps: the primary one, or else the one at work.
func (d *draft) setAddress(op string, at path, value jsontext.Value) error {
	kept, err := d.isKept(at)
	if err != nil || !kept {
		return err
	}
	found, certain := value, true
	if at.part == "" && !unassigned(value) {
		said, err := objects(value)
		if err != nil {
			return err
		}
		found, certain = addressOf(said)
		certain = certain || at.filter != ""
	}
	if op == add && d.Names.Email != "" && (!certain || unassigned(found)) {
		return nil // one more address beside the kept one
	}
	if unassigned(found) {
		found = nothing
	}
	d.Names.Email, err = text("the value of emails", found)
	return err
}

// isKept reports whether a path means the address that K02 keeps.
func (d *draft) isKept(at path) (bool, error) {
	if at.part != "" && at.part != "value" {
		return false, nil
	}
	if at.filter == "" {
		return true, nil
	}
	filter, err := parseFilter(at.filter)
	if err != nil {
		return false, &Fault{invalidPath, "in the path of emails only one comparison with eq is possible"}
	}
	switch filter {
	case comparison{"type", "work"}, comparison{"primary", "true"}:
		return true, nil
	}
	return filter.attribute == "value" && strings.EqualFold(filter.value, d.Names.Email), nil
}

// addressOf returns the value of the address to keep, and whether the IDM says that it is this one.
func addressOf(said []attributes) (value jsontext.Value, certain bool) {
	for _, mark := range [][2]string{{"primary", "true"}, {"type", "work"}} {
		for _, each := range said {
			if strings.EqualFold(strings.Trim(string(each[mark[0]]), `"`), mark[1]) {
				return each["value"], true
			}
		}
	}
	return said[0]["value"], false
}
