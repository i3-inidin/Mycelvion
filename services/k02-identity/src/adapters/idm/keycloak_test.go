// K02 as a client of a real Keycloak that is set up as K02 LLD part 4, 2 asks.

package idm_test

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

func TestPeopleSignInWithKeycloak(t *testing.T) {
	t.Parallel()
	there, own := idmtest.StartKeycloak(t), newExternal(t)
	there.Register(own.client(t))
	password := there.Hire(idmtest.Person{
		User: ada.User, Display: ada.Display, Email: ada.Email, Groups: []string{"/staff/works"},
	})
	connection := connect(t, settings(there.Issuer, there.Anchor), own)
	await(t, connection, "")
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
