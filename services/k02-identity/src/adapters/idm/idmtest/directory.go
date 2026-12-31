// The directory of the small IDM over SCIM 2.0, in which K02 reads who is there (K02 LLD 6.3).

package idmtest

import (
	"crypto/rand"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	directoryPath = "/directory"
	// perPage is how many accounts the small IDM gives at once, although K02 asks for more.
	perPage = 2
)

// Account is somebody in the directory of the small IDM.
type Account struct {
	Person
	// External is their identifier in a directory behind the IDM.
	External string
	// Disabled people cannot sign in any more. About Silent ones the IDM does not say whether they can.
	Disabled, Silent bool
}

// Directory returns the address of the directory.
func (i *IDM) Directory() string { return i.Address + directoryPath }

// Employ makes these the only people in the directory. The groups are there as well, without members.
func (i *IDM) Employ(people []Account, groups ...string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.accounts, i.groups = people, groups
}

// Passes returns what K02 has asked for with each of its tokens for the directory.
func (i *IDM) Passes() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.passes)
}

// admit gives K02 a token for the directory.
func (i *IDM) admit(w http.ResponseWriter, r *http.Request) {
	pass := rand.Text()
	i.valid[pass] = true
	i.passes = append(i.passes, r.PostFormValue("scope"))
	i.answer(w, http.StatusOK, changed(i.fault.Pass, map[string]any{
		"token_type": "Bearer", "access_token": pass, "expires_in": 300,
	}))
}

// guard lets somebody with a token read the directory, unless a fault answers.
func (i *IDM) guard(answer http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pass, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		i.mu.Lock()
		fault, allowed := i.fault.Directory, i.valid[pass]
		i.mu.Unlock()
		switch {
		case fault != nil && fault(w, r):
		case !allowed:
			http.Error(w, "no token for the directory", http.StatusUnauthorized)
		default:
			i.mu.Lock()
			defer i.mu.Unlock()
			answer(w, r)
		}
	}
}

// people answers with some people, or with the one who has an identifier in the directory behind.
func (i *IDM) people(w http.ResponseWriter, r *http.Request) {
	query, found := r.URL.Query(), i.accounts
	if filter := query.Get("filter"); filter != "" {
		found = slices.DeleteFunc(slices.Clone(found), func(each Account) bool {
			return filter != "externalId eq "+strconv.Quote(each.External)
		})
	}
	start, err := strconv.Atoi(query.Get("startIndex"))
	if err != nil {
		start = 1
	}
	part := found[min(start-1, len(found)):]
	resources := []any{}
	for _, each := range part[:min(perPage, len(part))] {
		resources = append(resources, i.describe(each))
	}
	i.answer(w, http.StatusOK, map[string]any{
		"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
		"totalResults": len(found), "startIndex": start, "itemsPerPage": len(resources), "Resources": resources,
	})
}

// describe returns an account in the form that Keycloak has as well: without a name for display and, when
// the person is in no group, without groups.
func (i *IDM) describe(each Account) map[string]any {
	first, last, _ := strings.Cut(each.Display, " ")
	said := map[string]any{
		"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:User"}, "id": each.Subject,
		"userName": each.User, "active": !each.Disabled,
		"name": map[string]any{"givenName": first, "familyName": last},
	}
	if each.External != "" {
		said["externalId"] = each.External
	}
	if each.Silent {
		delete(said, "active")
	}
	if each.Email != "" {
		said["emails"] = []any{map[string]any{"value": each.Email, "primary": true}}
	}
	var groups []any
	for _, group := range each.Groups {
		groups = append(groups, map[string]any{"value": group, "display": "Name of " + group, "type": "direct"})
	}
	if len(groups) > 0 {
		said["groups"] = groups
	}
	return changed(i.fault.Account, said)
}

// onePerson answers whether somebody is there.
func (i *IDM) onePerson(w http.ResponseWriter, r *http.Request) {
	index := slices.IndexFunc(i.accounts, func(each Account) bool { return each.Subject == r.PathValue("id") })
	if index < 0 {
		i.answer(w, http.StatusNotFound, map[string]any{"status": "404"})
		return
	}
	i.answer(w, http.StatusOK, i.describe(i.accounts[index]))
}

// oneGroup answers whether a group is there.
func (i *IDM) oneGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !slices.Contains(i.groups, id) && !slices.ContainsFunc(i.accounts, func(each Account) bool {
		return slices.Contains(each.Groups, id)
	}) {
		i.answer(w, http.StatusNotFound, map[string]any{"status": "404"})
		return
	}
	i.answer(w, http.StatusOK, map[string]any{"id": id})
}
