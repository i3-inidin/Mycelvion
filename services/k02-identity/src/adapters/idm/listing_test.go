// Tests of how K02 reads the directory of an IDM (K02 LLD 6.3).

package idm_test

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"
)

// known returns a connection to an IDM that knows K02.
func known(t *testing.T, there *idmtest.IDM) *idm.Connection {
	t.Helper()
	own := newExternal(t)
	there.Register(own.client(t))
	connection, err := idm.Open(settings(there.Address, there.Anchor), own, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return connection
}

// status lets the directory answer every request with a status.
func status(code int) idmtest.Fault {
	return idmtest.Fault{Directory: func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(code)
		return true
	}}
}

func TestAnIDMListsItsPeople(t *testing.T) {
	there := idmtest.New(t)
	there.Employ([]idmtest.Account{
		{Person: ada, External: "S-1"},
		{Person: idmtest.Person{Subject: "4b2a", User: "grace"}, External: "S-2", Disabled: true},
		{Person: idmtest.Person{Subject: "0001", User: "root"}, Silent: true},
	})
	expected := []reconcile.Entry{
		{Subject: "7f1c", Active: new(true), Groups: []string{"g-staff"},
			Names: directory.Names{Display: "Ada Example", User: "ada", Email: "ada@example.org"}},
		{Subject: "4b2a", Active: new(false), Names: directory.Names{User: "grace"}},
		{Subject: "0001", Names: directory.Names{User: "root"}},
	}
	own := known(t, there)
	found, err := own.Listing(idm.ListingSettings{Address: there.Directory()}).People(t.Context())
	if err != nil || !reflect.DeepEqual(found, expected) {
		t.Errorf("listed %+v, %v", found, err)
	}
	// The identifiers of a directory behind the IDM; an administrator of the IDM itself has none.
	expected[0].Subject, expected[1].Subject, expected[2].Subject = "S-1", "S-2", ""
	behind := idm.ListingSettings{Address: there.Directory(), SubjectAttribute: "externalId"}
	found, err = own.Listing(behind).People(t.Context())
	if err != nil || !reflect.DeepEqual(found, expected) {
		t.Errorf("by the other identifier %+v, %v", found, err)
	}
}

func TestTheNamesInADirectory(t *testing.T) {
	emails := []any{
		map[string]any{"value": "old@example.org"}, map[string]any{"value": "ada@example.org", "primary": true},
	}
	for name, test := range map[string]struct {
		account  map[string]any
		expected directory.Names
	}{
		"nothing": {map[string]any{}, directory.Names{}},
		"a name for display": {
			map[string]any{"displayName": "Ada", "name": map[string]any{"formatted": "Ms. Example"}},
			directory.Names{Display: "Ada"},
		},
		"a formatted name": {
			map[string]any{"name": map[string]any{"formatted": "Ms. Example", "givenName": "Ada"}},
			directory.Names{Display: "Ms. Example"},
		},
		"only a family name": {
			map[string]any{"name": map[string]any{"familyName": "Example"}}, directory.Names{Display: "Example"},
		},
		"several addresses":   {map[string]any{"emails": emails}, directory.Names{Email: "ada@example.org"}},
		"no primary address":  {map[string]any{"emails": emails[:1]}, directory.Names{Email: "old@example.org"}},
		"names in other case": {map[string]any{"USERNAME": "ada"}, directory.Names{User: "ada"}},
	} {
		there := idmtest.New(t)
		there.Employ([]idmtest.Account{{Person: ada}})
		there.Say(idmtest.Fault{Account: func(said map[string]any) {
			clear(said)
			maps.Copy(said, test.account)
		}})
		found, err := known(t, there).Listing(idm.ListingSettings{Address: there.Directory()}).People(t.Context())
		if err != nil || len(found) != 1 || found[0].Names != test.expected {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
	}
}

func TestOnlyAClearAnswerSaysThatSomebodyIsGone(t *testing.T) {
	there, ctx := idmtest.New(t), t.Context()
	there.Employ([]idmtest.Account{{Person: ada, External: `S "1"`}}, "g-empty")
	own := known(t, there)
	people := own.Listing(idm.ListingSettings{Address: there.Directory(), SubjectAttribute: "id"})
	behind := own.Listing(idm.ListingSettings{Address: there.Directory(), SubjectAttribute: "externalId"})
	for name, test := range map[string]struct {
		ask      func(ctx context.Context, id string) (bool, error)
		id       string
		expected bool
	}{
		"somebody":                       {people.HasPerson, "7f1c", true},
		"nobody":                         {people.HasPerson, "7f1c/../4b2a?x", false},
		"by the other identifier":        {behind.HasPerson, `S "1"`, true},
		"nobody by the other identifier": {behind.HasPerson, "7f1c", false},
		"a group":                        {people.HasGroup, "g-staff", true},
		"a group without members":        {people.HasGroup, "g-empty", true},
		"no group":                       {people.HasGroup, "g-gone", false},
	} {
		there.Say(idmtest.Fault{})
		if found, err := test.ask(ctx, test.id); err != nil || found != test.expected {
			t.Errorf("%s: %v, %v", name, found, err)
		}
		for _, code := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
			there.Say(status(code))
			if found, err := test.ask(ctx, test.id); err == nil || found {
				t.Errorf("%s: with status %d %v", name, code, found)
			}
		}
	}
}

func TestAnErrorDoesNotSayWhomItIsAbout(t *testing.T) {
	there := idmtest.New(t)
	own := known(t, there).Listing(idm.ListingSettings{Address: there.Directory()})
	there.Employ([]idmtest.Account{{Person: ada}})
	if _, err := own.People(t.Context()); err != nil {
		t.Fatal(err)
	}
	there.Stop()
	if _, err := own.HasPerson(t.Context(), "7f1c"); err == nil || strings.Contains(err.Error(), "7f1c") {
		t.Errorf("error %v", err)
	}
}

func TestK02GetsATokenForTheDirectory(t *testing.T) {
	there, ctx := idmtest.New(t), t.Context()
	there.Employ([]idmtest.Account{{Person: ada}})
	own := known(t, there).Listing(idm.ListingSettings{
		Address: there.Directory(), Scopes: []string{"people:read", "groups:read"},
	})
	ask := func(words string) {
		t.Helper()
		_, err := own.HasPerson(ctx, "7f1c")
		if (words == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), words)) {
			t.Errorf("error %v instead of %q", err, words)
		}
	}
	ask("")
	ask("")
	if passes := there.Passes(); !slices.Equal(passes, []string{"people:read groups:read"}) {
		t.Errorf("tokens for %q", passes)
	}
	// A token that the directory refuses is not used again.
	there.Say(status(http.StatusUnauthorized))
	ask("status 401")
	there.Say(idmtest.Fault{})
	ask("")
	if passes := there.Passes(); len(passes) != 2 {
		t.Errorf("tokens for %q", passes)
	}
	// One that ends soon is good for one request.
	there.Say(status(http.StatusUnauthorized))
	ask("status 401")
	there.Say(idmtest.Fault{Pass: func(said map[string]any) { said["expires_in"] = 10 }})
	ask("")
	ask("")
	if passes := there.Passes(); len(passes) != 4 {
		t.Errorf("tokens for %q", passes)
	}
	there.Say(idmtest.Fault{Pass: func(said map[string]any) { said["token_type"] = "DPoP" }})
	ask("none that K02 can use")
	there.Register(newExternal(t).client(t))
	ask("invalid_client")
}
