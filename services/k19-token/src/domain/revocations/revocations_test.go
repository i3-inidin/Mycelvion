package revocations_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// noon is when the access token was issued. The person had signed in two hours earlier.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

func TestARevocationEndsWhatIsOlder(t *testing.T) {
	token := revocations.Basis{Seen: 5, Authorized: noon, SignedIn: noon.Add(-2 * time.Hour)}
	for name, each := range map[string]struct {
		taken revocations.Revocation
		ends  bool
	}{
		"a halt before the request began":     {revocations.Revocation{Number: 5}, false},
		"a halt while the request is running": {revocations.Revocation{Number: 6}, true},
		"a closed plan":                       {revocations.Revocation{Number: 4, Before: revocations.Forever}, true},
		"an agent revoked before the access token was issued": {
			revocations.Revocation{
				Number: 6, Reach: revocations.Reach{Scope: revocations.Agent}, Before: noon,
			}, false,
		},
		"an agent revoked afterwards": {
			revocations.Revocation{
				Number: 4, Reach: revocations.Reach{Scope: revocations.Agent}, Before: noon.Add(time.Second),
			}, true,
		},
		"a person who has not signed in again": {
			revocations.Revocation{
				Number: 4, Reach: revocations.Reach{Scope: revocations.Principal}, Before: noon.Add(-time.Hour),
			}, true,
		},
		"a person who has signed in again": {
			revocations.Revocation{
				Number: 6, Reach: revocations.Reach{Scope: revocations.Principal}, Before: noon.Add(-3 * time.Hour),
			}, false,
		},
	} {
		if ends := each.taken.Ends(token); ends != each.ends {
			t.Errorf("%s: %t", name, ends)
		}
	}
}
