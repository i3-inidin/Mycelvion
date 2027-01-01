// Tests of what the descriptions of the units make of the event transport.

package installation_test

import (
	"encoding/json/v2"
	"os"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// rights are what one user may do in one direction, as the event transport reads them.
type rights struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

// unlimited reports whether the event transport takes these rights for no limit: it does so with an
// empty list, too.
func (r rights) unlimited() bool {
	return len(r.Allow) == 0 && !slices.Contains(r.Deny, ">")
}

func TestNoUnitHasUnlimitedRightsOnTheEventTransport(t *testing.T) {
	loaded, err := installation.Load(os.DirFS(repository))
	if err != nil {
		t.Fatal(err)
	}
	units := loaded.Events()
	text, err := transport.Configuration(transport.Server{Installation: "test", Administrator: "k18-setup"}, units)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Authorization struct {
			Users []struct {
				User        string            `json:"user"`
				Permissions map[string]rights `json:"permissions"`
			} `json:"users"`
		} `json:"authorization"`
	}
	if err := json.Unmarshal(text, &file); err != nil {
		t.Fatal(err)
	}
	users := file.Authorization.Users
	if len(units) == 0 || len(users) != len(units)+1 {
		t.Fatalf("%d users for %d units and the administrator", len(users), len(units))
	}
	for _, user := range users {
		for _, direction := range []string{"publish", "subscribe"} {
			if user.Permissions[direction].unlimited() {
				t.Errorf("%s has no limit to %s", user.User, direction)
			}
		}
	}
}
