// People in the form in which SCIM shows them (RFC 7643, 4.1).

package scim

import (
	"net/url"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// usersPath is the place of people below the address of K02.
const usersPath = "/scim/v2/Users/"

// resource returns a person with everything that K02 keeps about them. What they do not have is
// missing.
func (s *Service) resource(person *directory.Person, names directory.Names) map[string]any {
	schemas := []string{userSchema, ownSchema}
	made := map[string]any{
		"id": person.Pseudonym, "externalId": person.Subject.ID, "active": person.State == directory.Active,
		ownSchema: map[string]any{"pseudonym": person.Pseudonym, "areas": person.Areas},
		"meta": map[string]any{
			"resourceType": "User", "location": s.place(person),
			"created": wire.At(person.Created), "lastModified": wire.At(person.Updated),
		},
	}
	for name, value := range map[string]string{"userName": names.User, "displayName": names.Display} {
		if value != "" {
			made[name] = value
		}
	}
	if names.Email != "" {
		made["emails"] = []any{map[string]any{"value": names.Email, "primary": true}}
	}
	if person.Manager != "" {
		schemas = append(schemas, enterpriseSchema)
		made[enterpriseSchema] = map[string]any{"manager": map[string]any{"value": person.Manager}}
	}
	made["schemas"] = schemas
	return made
}

// place returns the address of a person.
func (s *Service) place(person *directory.Person) string {
	return s.address + usersPath + string(person.Pseudonym)
}

// chosen leaves out what the request does not want. The schemas and the id are always there (RFC 7644,
// 3.9).
func chosen(resource map[string]any, query url.Values) map[string]any {
	wanted, unwanted := top(query.Get("attributes")), top(query.Get("excludedAttributes"))
	for name := range resource {
		lower := strings.ToLower(name)
		if lower == "schemas" || lower == "id" {
			continue
		}
		if unwanted[lower] || (len(wanted) > 0 && !wanted[lower]) {
			delete(resource, name)
		}
	}
	return resource
}

// top returns the members of a resource, in lower case, in which the named attributes are.
func top(list string) map[string]bool {
	members := map[string]bool{}
	for name := range strings.SplitSeq(strings.ToLower(list), ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		name = strings.TrimPrefix(name, strings.ToLower(userSchema)+":")
		member := ""
		for _, extension := range []string{strings.ToLower(enterpriseSchema), strings.ToLower(ownSchema)} {
			if strings.HasPrefix(name, extension) {
				member = extension
			}
		}
		if member == "" {
			member, _, _ = strings.Cut(name, ".")
		}
		members[member] = true
	}
	return members
}
