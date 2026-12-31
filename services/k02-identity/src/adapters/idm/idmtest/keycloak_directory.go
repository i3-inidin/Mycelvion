// The directory of Keycloak over its SCIM API, opened for K02 as K02 LLD part 4, 2 asks, and what the
// customer's administrator does there with people.

package idmtest

import (
	"encoding/json/v2"
	"net/http"
	"net/url"
)

// Directory returns the address of the realm's directory.
func (k *Keycloak) Directory() string { return k.Issuer + "/scim/v2" }

// Open lets a registered client read the directory. Its service account gets the role for that, and so
// does the scope of its tokens, because a token has only the roles that are in both.
func (k *Keycloak) Open(client string) {
	k.t.Helper()
	var account struct {
		ID string `json:"id"`
	}
	own := "/customer/clients/" + k.find("/customer/clients?"+url.Values{"clientId": {client}}.Encode())
	k.read(own+"/service-account-user", &account)
	management, role := k.viewer()
	k.administer(http.MethodPost, own+"/scope-mappings/clients/"+management, role)
	k.administer(http.MethodPost, "/customer/users/"+account.ID+"/role-mappings/clients/"+management, role)
}

// Promote gives somebody a right of an administrator. SCIM then says little about them.
func (k *Keycloak) Promote(user string) {
	k.t.Helper()
	management, role := k.viewer()
	k.administer(http.MethodPost, k.account(user)+"/role-mappings/clients/"+management, role)
}

// Disable keeps somebody from signing in.
func (k *Keycloak) Disable(user string) {
	k.t.Helper()
	var account map[string]any
	place := k.account(user)
	k.read(place, &account)
	account["enabled"] = false
	k.administer(http.MethodPut, place, account)
}

// Dismiss deletes the account of somebody.
func (k *Keycloak) Dismiss(user string) {
	k.t.Helper()
	k.administer(http.MethodDelete, k.account(user), nil)
}

// viewer returns the role that may see people and groups, and the client to which it belongs.
func (k *Keycloak) viewer() (management string, role []any) {
	k.t.Helper()
	management = k.find("/customer/clients?" + url.Values{"clientId": {"realm-management"}}.Encode())
	var found map[string]any
	k.read("/customer/clients/"+management+"/roles/view-users", &found)
	return management, []any{found}
}

// account returns the place of somebody's account.
func (k *Keycloak) account(user string) string {
	k.t.Helper()
	return "/customer/users/" + k.find("/customer/users?"+url.Values{"username": {user}, "exact": {"true"}}.Encode())
}

// find returns the identifier of the only thing that a query finds.
func (k *Keycloak) find(query string) string {
	k.t.Helper()
	var found []struct {
		ID string `json:"id"`
	}
	if k.read(query, &found); len(found) != 1 {
		k.t.Fatalf("Keycloak finds %d for %s", len(found), query)
	}
	return found[0].ID
}

// read reads something over the interface for administrators.
func (k *Keycloak) read(path string, into any) {
	k.t.Helper()
	if err := json.Unmarshal(k.administer(http.MethodGet, path, nil), into); err != nil {
		k.t.Fatal(err)
	}
}
