// K02 as a client of a real Keycloak that is set up as K02 LLD part 4, 2 asks.

package idm_test

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

func TestK02WorksWithKeycloak(t *testing.T) {
	t.Parallel()
	there, own := idmtest.StartKeycloak(t), newExternal(t)
	there.Register(own.client(t))
	password := there.Hire(idmtest.Person{
		User: ada.User, Display: ada.Display, Email: ada.Email, Groups: []string{"/staff/works"},
	})
	connection := connect(t, settings(there.Issuer, there.Anchor), own)
	await(t, connection, "")
	subject := signsIn(t, there, connection, password)
	there.Open(clientID)
	lists(t, there, connection.Listing(idm.ListingSettings{Address: there.Directory()}), subject)
}

// signsIn lets Ada sign in in every way that K02 asks for, and returns who she is at Keycloak.
func signsIn(t *testing.T, there *idmtest.Keycloak, connection *idm.Connection, password string) string {
	t.Helper()
	browser := idmtest.NewBrowser(t, home, there.Way())
	first := attempt()
	stays(t, browser.Open(begin(t, connection, first)))
	stays(t, browser.Login(ada.User, "wrong"))
	said, err := complete(t, connection, first, browser.Login(ada.User, password))
	if err != nil {
		t.Fatal(err)
	}
	checkAda(t, said, there.Issuer)

	// Keycloak knows the browser now and asks only when K02 wants a new sign-in.
	second := attempt()
	same, err := complete(t, connection, second, browser.Open(begin(t, connection, second)))
	if err != nil || same.Subject != said.Subject {
		t.Errorf("the second time %+v, %v", same, err)
	}
	fresh := attempt()
	fresh.Again, fresh.MaxAge = true, 5*time.Minute
	stays(t, browser.Open(begin(t, connection, fresh)))
	again, err := complete(t, connection, fresh, browser.Login(ada.User, password))
	if err != nil || again.Subject != said.Subject || again.SignedIn.Before(said.SignedIn) {
		t.Errorf("after a new sign-in %+v, %v", again, err)
	}
	return said.Subject.ID
}

// lists checks that Keycloak's directory says the same about people and groups as a sign-in, and what it
// says about those who cannot sign in.
func lists(t *testing.T, there *idmtest.Keycloak, own *idm.Listing, subject string) {
	t.Helper()
	for _, user := range []string{"grace", "root"} {
		there.Hire(idmtest.Person{
			User: user, Display: "Some One", Email: user + "@example.org", Groups: []string{"/staff"},
		})
	}
	there.Disable("grace")
	there.Promote("root")
	people, err := own.People(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found, grace := map[string]string{}, ""
	for _, each := range people {
		slices.Sort(each.Groups)
		active := "silent"
		if each.Active != nil {
			active = strconv.FormatBool(*each.Active)
		}
		found[each.Names.User] = fmt.Sprintf("%s %v %s %s", active, each.Groups, each.Names.Display, each.Names.Email)
		if each.Subject == "" || (each.Subject == subject) != (each.Names.User == ada.User) {
			t.Errorf("%s has the identifier %q", each.Names.User, each.Subject)
		}
		if each.Names.User == "grace" {
			grace = each.Subject
		}
	}
	if expected := map[string]string{
		"ada":   "true [g-staff g-works] Ada Example ada@example.org",
		"grace": "false [g-staff] Some One grace@example.org",
		// Keycloak says no more about somebody who may administrate it.
		"root": "silent []  ",
	}; !maps.Equal(found, expected) {
		t.Errorf("listed %q", found)
	}
	there.Dismiss("grace")
	for _, test := range []struct {
		ask      func(ctx context.Context, id string) (bool, error)
		id       string
		expected bool
	}{
		{own.HasPerson, subject, true}, {own.HasPerson, grace, false},
		{own.HasGroup, "g-staff", true}, {own.HasGroup, "g-works", true}, {own.HasGroup, "g-gone", false},
	} {
		if says, err := test.ask(t.Context(), test.id); err != nil || says != test.expected {
			t.Errorf("asked for %s: %v, %v", test.id, says, err)
		}
	}
}

// stays checks that the person is still at the IDM, which wants something from them.
func stays(t *testing.T, back *url.URL) {
	t.Helper()
	if back != nil {
		t.Fatalf("the IDM lets the browser go to %s%s without a password", back.Host, back.Path)
	}
}

// checkAda compares what Keycloak says with the account it has.
func checkAda(t *testing.T, said *signin.Statement, issuer string) {
	t.Helper()
	if said.Names != (directory.Names{Display: ada.Display, User: ada.User, Email: ada.Email}) {
		t.Errorf("names %+v", said.Names)
	}
	slices.Sort(said.Groups)
	if !slices.Equal(said.Groups, []string{"g-staff", "g-works"}) {
		t.Errorf("groups %v", said.Groups)
	}
	if said.Subject.ID == "" || said.Subject.Issuer != issuer || time.Since(said.SignedIn) > time.Minute {
		t.Errorf("somebody else, or at another time: %+v", said)
	}
}
