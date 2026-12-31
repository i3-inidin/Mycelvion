// Tests of changes to a person in the forms of Entra ID, Okta and the RFC (RFC 7644, 3.5.2).

package scim_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// patch puts operations into a request.
func patch(operations string) string {
	return `{"schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"], "Operations": [` + operations + `]}`
}

func TestAnIDMChangesAPersonInItsOwnWay(t *testing.T) {
	const kept, none = "[map[primary:true value:ada@example.org]]", "<nil>"
	other := strings.Replace(kept, "ada@", "al@", 1)
	for _, test := range []struct{ operations, name, value string }{
		// Entra ID
		{`{"op": "Replace", "path": "active", "value": "False"}`, "active", "false"},
		{`{"op": "Add", "value": {"displayName": "Ada L.", "active": true}}`, "displayName", "Ada L."},
		{`{"op": "Replace", "path": "emails[type eq \"work\"].value", "value": "al@example.org"}`, "emails", other},
		{`{"op": "Add", "path": "emails[type eq \"work\"].value", "value": "al@example.org"}`, "emails", other},
		{`{"op": "Replace", "value": {"emails[type eq \"work\"].value": "al@example.org", "x": 1}}`, "emails", other},
		{`{"op": "Replace", "path": "name.givenName", "value": "Al"}`, "displayName", "Ada Example"},
		{`{"op": "Remove", "path": "displayName"}`, "displayName", none},
		// Okta
		{`{"op": "replace", "value": {"active": false}}`, "active", "false"},
		// The RFC
		{`{"op": "add", "path": "emails", "value": [{"value": "al@home.example", "type": "home"}]}`, "emails", kept},
		{`{"op": "add", "path": "emails", "value": [{"value": "al@example.org", "primary": true}]}`, "emails", other},
		{`{"op": "replace", "path": "emails", "value":
			[{"value": "al@home.example"}, {"value": "al@example.org", "primary": true}]}`, "emails", other},
		{`{"op": "replace", "path": "emails", "value": [{"value": "al@example.org"}]}`, "emails", other},
		{`{"op": "replace", "path": "emails[type eq \"home\"].value", "value": "a"}`, "emails", kept},
		{`{"op": "replace", "path": "emails[type eq \"work\"].display", "value": "a"}`, "emails", kept},
		{`{"op": "remove", "path": "emails"}`, "emails", none},
		{`{"op": "replace", "path": "emails", "value": []}`, "emails", none},
		{`{"op": "remove", "path": "emails[value eq \"Ada@example.org\"]"}`, "emails", none},
		{`{"op": "remove", "path": "emails[value eq \"al@example.org\"]"}`, "emails", kept},
		{`{"op": "replace", "path": "displayName", "value": null}`, "displayName", none},
		{`{"op": "add", "path": "displayName", "value": null}`, "displayName", "Ada Example"},
		{`{"op": "replace", "path": "addresses[type eq \"a\" or type eq \"b\"].x", "value": 1}`, "active", "true"},
		{`{"op": "add", "path": "urn:example:1.0:User:colour", "value": "blue"}`, "active", "true"},
		{`{"op": "replace", "path": "active", "value": false},
			{"op": "replace", "path": "active", "value": true}`, "active", "true"},
		{`{"op": "replace", "path": "urn:ietf:params:scim:schemas:core:2.0:User:userName", "value": "al"}`,
			"userName", "al"},
	} {
		running := start(t)
		answer := running.send(http.MethodPatch, running.create(), patch(test.operations))
		if answer.status != http.StatusOK || answer.text(test.name) != test.value {
			t.Errorf("%s: %d, %s is %q", test.operations, answer.status, test.name, answer.text(test.name))
		}
	}
}

func TestAnIDMNamesAManager(t *testing.T) {
	running := start(t)
	place := running.create()
	made := running.send(http.MethodPost, users, `{"externalId": "4b2a", "userName": "grace"}`)
	grace, path := made.text("id"), `"path": "`+enterprise+`:manager"`
	want := "map[manager:map[value:" + grace + "]]"
	for _, set := range []string{
		`{"op": "Add", ` + path + `, "value": "` + grace + `"}`,
		`{"op": "Add", ` + path + `, "value": [{"$ref": "../Users/` + grace + `", "value": "` + grace + `"}]}`,
		`{"op": "replace", ` + path + `, "value": {"value": "` + grace + `", "displayName": "Grace"}}`,
		`{"op": "replace", "path": "manager.value", "value": "` + grace + `"}`,
		`{"op": "replace", "value": {"` + enterprise + `": {"manager": {"value": "` + grace + `"}}}}`,
		`{"op": "replace", "path": "` + enterprise + `", "value": {"manager": "` + grace + `", "department": "x"}}`,
	} {
		if answer := running.send(http.MethodPatch, place, patch(set)); answer.text(enterprise) != want {
			t.Errorf("%s: %+v", set, answer)
		}
		for _, end := range []string{
			`{"op": "Remove", ` + path + `}`, `{"op": "remove", "path": "` + enterprise + `"}`,
			`{"op": "replace", ` + path + `, "value": ""}`, `{"op": "replace", ` + path + `, "value": {"value": ""}}`,
			`{"op": "replace", ` + path + `, "value": "p-01h2xcejqtf2nbrexx3vqjhp41"}`,
		} {
			running.send(http.MethodPatch, place, patch(set))
			if answer := running.send(http.MethodPatch, place, patch(end)); answer.text(enterprise) != "<nil>" {
				t.Errorf("%s: %+v", end, answer)
			}
		}
	}
}

func TestWhatIsNotUnderstoodChangesNothing(t *testing.T) {
	const right = `{"op": "replace", "path": "displayName", "value": "Al"}, `
	for _, test := range []struct{ operations, kind string }{
		{`{"op": "move", "path": "active", "value": true}`, "invalidSyntax"},
		{`{"op": "replace", "path": "active"}`, "invalidSyntax"},
		{`{"op": "replace", "value": {"active": true, "Active": false}}`, "invalidSyntax"},
		{`{"op": "replace", "value": "active"}`, "invalidSyntax"},
		{`{"op": "add", "path": "emails", "value": ["al@example.org"]}`, "invalidSyntax"},
		{`{"path": "active", "value": true}`, "invalidSyntax"},
		{`{"op": "remove"}`, "noTarget"},
		{`{"op": "replace", "path": "emails[type eq", "value": "a"}`, "invalidPath"},
		{`{"op": "replace", "path": "emails[type eq \"a\" or type eq \"b\"]", "value": 1}`, "invalidPath"},
		{`{"op": "replace", "path": "active", "value": "perhaps"}`, "invalidValue"},
		{`{"op": "replace", "path": "displayName", "value": {"value": "Al"}}`, "invalidValue"},
		{`{"op": "replace", "path": "manager", "value": [{}, {}]}`, "invalidValue"},
		{`{"op": "remove", "path": "active"}`, "mutability"},
		{`{"op": "remove", "path": "userName"}`, "mutability"},
		{`{"op": "remove", "path": "externalId"}`, "mutability"},
		{`{"op": "replace", "path": "externalId", "value": "7f1d"}`, "mutability"},
	} {
		running := start(t)
		place := running.create()
		answer := running.send(http.MethodPatch, place, patch(right+test.operations))
		if answer.status != http.StatusBadRequest || answer.text("scimType") != test.kind ||
			answer.text("detail") == "" {
			t.Errorf("%s: %+v", test.operations, answer)
		}
		if found := running.send(http.MethodGet, place, ""); found.text("displayName") != "Ada Example" {
			t.Errorf("%s: the first operation has its effect", test.operations)
		}
	}
}

func TestAChangeWithoutActiveIsNoSuspension(t *testing.T) {
	running := start(t)
	place := running.create()
	// The person is suspended because of a listing, not because of a push.
	for subject, person := range running.people.All {
		person.State, person.Source = directory.Suspended, directory.Reconcile
		running.people.All[subject] = person
	}
	for _, test := range []struct {
		operation string
		source    directory.Source
	}{
		{`{"op": "replace", "path": "displayName", "value": "Al"}`, directory.Reconcile},
		{`{"op": "replace", "path": "active", "value": false}`, directory.SCIM},
	} {
		answer := running.send(http.MethodPatch, place, patch(test.operation))
		if answer.status != http.StatusOK || answer.text("active") != "false" || answer.text("displayName") != "Al" {
			t.Errorf("%s: %+v", test.operation, answer)
		}
		for _, person := range running.people.All {
			if person.Source != test.source {
				t.Errorf("%s: kept by %s", test.operation, person.Source)
			}
		}
	}
}
