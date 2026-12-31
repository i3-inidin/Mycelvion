// The customer's identity provider as its administrator has set it up: groups, people, and the platform
// as a client, the way K02 asks for it (K02 LLD part 4, section 2).

package outside

import (
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"slices"
)

const (
	realmName = "customer"
	// platformName is the name under which the customer's administrator has registered the platform, and
	// connection the one of the customer in the configuration of K02.
	platformName = "mycelvion"
	connection   = "staff"
	// everybody is the group of all people who may use the platform.
	everybody = "staff"
	// groupAttribute has the identifier of a group. Its value is the name here, so that the shipped rules
	// of K03 find the groups they name.
	groupAttribute = "group-id"
	// administration is the program with which the customer's administrator changes accounts. It is the
	// client of the realm that may do so.
	administration = "administration"
	// management is the client of Keycloak that has the rights over a realm as its roles.
	management = "realm-management"

	issuer = "https://" + ProviderHost + "/realms/" + realmName
	// listing is where the platform reads who is there (K02 LLD 6.3).
	listing = issuer + "/scim/v2"
)

// further are the groups that have more than two people, because a check takes the platform away from some
// of them.
var further = map[string]int{"model-admins": 4}

// person is somebody who works for the customer.
type person struct {
	Name     string   `json:"name"`
	Password string   `json:"password"`
	Groups   []string `json:"groups"`
}

// peopleOf returns two people for each group, because some orders need a second person, more for one whose
// people leave, and two who are in no group but that of everybody.
func peopleOf(groups []string) []person {
	var people []person
	for _, group := range slices.Concat(groups, []string{everybody}) {
		for number := range 2 + further[group] {
			people = append(people, person{
				Name: fmt.Sprintf("%s-%d", group, number+1), Password: rand.Text(),
				Groups: slices.Compact([]string{everybody, group}),
			})
		}
	}
	return people
}

// object is a part of the document.
type object = map[string]any

// realmOf returns the document that Keycloak reads at its first start. The secret is that of the customer's
// administrator.
func realmOf(groups []string, people []person, secret string) ([]byte, error) {
	var known []object
	accounts := []object{accountOf(platformName, "view-users"), accountOf(administration, "manage-users")}
	for _, group := range slices.Concat(groups, []string{everybody}) {
		// Keycloak's directory knows a group by its ID only, so that is the identifier as well.
		known = append(known, object{
			"id": group, "name": group, "attributes": object{groupAttribute: []string{group}},
		})
	}
	for _, each := range people {
		paths := make([]string, len(each.Groups))
		for index, group := range each.Groups {
			paths[index] = "/" + group
		}
		accounts = append(accounts, object{
			"username": each.Name, "firstName": each.Name, "lastName": "Example", "enabled": true,
			"email": each.Name + "@example.org", "emailVerified": true, "groups": paths,
			"credentials": []object{{"type": "password", "value": each.Password, "temporary": false}},
		})
	}
	return json.Marshal(object{
		"realm": realmName, "enabled": true, "sslRequired": "external", "registrationAllowed": false,
		"scimApiEnabled": true, "groups": known, "users": accounts,
		"clients": []object{platform(), {
			"clientId": administration, "enabled": true, "protocol": "openid-connect", "standardFlowEnabled": false,
			"serviceAccountsEnabled": true, "clientAuthenticatorType": "client-secret", "secret": secret,
		}},
		"clientScopeMappings": object{management: []object{{"client": platformName, "roles": []string{"view-users"}}}},
	}, json.Deterministic(true))
}

// accountOf returns the account under which a client works by itself, with a right over the realm.
func accountOf(client, right string) object {
	return object{
		"username": "service-account-" + client, "enabled": true, "serviceAccountClientId": client,
		"clientRoles": object{management: []string{right}},
	}
}

// platform returns the platform as a client. Its tokens for the directory allow nothing but to read it.
func platform() object {
	// Keycloak's own claim for groups has names, which can change. This one has the identifiers.
	identifiers := object{
		"name": "groups", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
		"config": map[string]string{
			"user.attribute": groupAttribute, "aggregate.attrs": "true", "multivalued": "true",
			"claim.name": "groups", "jsonType.label": "String", "id.token.claim": "true",
		},
	}
	reading := object{
		"name": "directory", "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
		"config": map[string]string{"included.custom.audience": listing, "access.token.claim": "true"},
	}
	return object{
		"clientId": platformName, "enabled": true, "protocol": "openid-connect", "standardFlowEnabled": true,
		"redirectUris":            []string{"https://" + PlatformHost + "/v1/callback/" + connection},
		"serviceAccountsEnabled":  true,
		"fullScopeAllowed":        false,
		"clientAuthenticatorType": "client-jwt",
		"attributes": map[string]string{
			"use.jwks.url": "true", "jwks.url": "http://" + CustomerName + ":" + innerPort + keysPath,
			"token.endpoint.auth.signing.alg": "ES256", "pkce.code.challenge.method": "S256",
		},
		"protocolMappers": []object{identifiers, reading},
	}
}
