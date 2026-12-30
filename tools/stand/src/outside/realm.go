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
)

// person is somebody who works for the customer.
type person struct {
	Name     string   `json:"name"`
	Password string   `json:"password"`
	Groups   []string `json:"groups"`
}

// peopleOf returns two people for each group, because some orders need a second person, and two who are
// in no group but that of everybody.
func peopleOf(groups []string) []person {
	var people []person
	for _, group := range slices.Concat(groups, []string{everybody}) {
		for number := range 2 {
			people = append(people, person{
				Name: fmt.Sprintf("%s-%d", group, number+1), Password: rand.Text(),
				Groups: slices.Compact([]string{everybody, group}),
			})
		}
	}
	return people
}

// realmOf returns the document that Keycloak reads at its first start.
func realmOf(groups []string, people []person) ([]byte, error) {
	type object = map[string]any
	var known, accounts []object
	for _, group := range slices.Concat(groups, []string{everybody}) {
		known = append(known, object{"name": group, "attributes": object{groupAttribute: []string{group}}})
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
	// Keycloak's own claim for groups has names, which can change. This one has the identifiers.
	identifiers := object{
		"name": "groups", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
		"config": map[string]string{
			"user.attribute": groupAttribute, "aggregate.attrs": "true", "multivalued": "true",
			"claim.name": "groups", "jsonType.label": "String", "id.token.claim": "true",
		},
	}
	platform := object{
		"clientId": platformName, "enabled": true, "protocol": "openid-connect", "standardFlowEnabled": true,
		"redirectUris":            []string{"https://" + PlatformHost + "/v1/callback/" + connection},
		"clientAuthenticatorType": "client-jwt",
		"attributes": map[string]string{
			"use.jwks.url": "true", "jwks.url": "http://" + CustomerName + ":" + innerPort + keysPath,
			"token.endpoint.auth.signing.alg": "ES256", "pkce.code.challenge.method": "S256",
		},
		"protocolMappers": []object{identifiers},
	}
	return json.Marshal(object{
		"realm": realmName, "enabled": true, "sslRequired": "external", "registrationAllowed": false,
		"groups": known, "users": accounts, "clients": []object{platform},
	}, json.Deterministic(true))
}
