// Tests of how an IDM that pushes its people proves itself (K02 LLD 6.1).

package push_test

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/push"
)

const day = 24 * time.Hour

// random returns what an administrator gives to an IDM.
func random() string { return rand.Text() + rand.Text() }

// ending returns what K02 knows about a token that ends at a time.
func ending(token string, end time.Time) push.Token {
	return push.Token{Hash: wire.SHA256([]byte(token)), End: end}
}

func TestATokenBelongsToOneConnection(t *testing.T) {
	now := time.Now()
	first, second, other, ended, short := random(), random(), random(), random(), rand.Text()
	idms, err := push.New([]push.Connection{
		{ID: "staff", Issuer: "https://idm.example.org", Tokens: []push.Token{
			ending(first, now.Add(time.Hour)), ending(second, now.Add(90*day)), ending(short, now.Add(day)),
		}},
		{ID: "partners", Issuer: "https://partners.example.org", Tokens: []push.Token{
			ending(other, now.Add(day)), ending(ended, now),
		}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	for token, connection := range map[string]string{first: "staff", second: "staff", other: "partners"} {
		found, err := idms.Of(token, now)
		if err != nil || found.ID != connection || idms.Issuer(found.ID) != found.Issuer {
			t.Errorf("token of %s belongs to %+v, %v", connection, found, err)
		}
	}
	for name, token := range map[string]string{
		"unknown": random(), "ended": ended, "too short": short, "none": "", "with a space": first + " ",
	} {
		if found, err := idms.Of(token, now); !errors.Is(err, push.ErrToken) || found.ID != "" {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
	}
	if _, err := idms.Of(first, now.Add(time.Hour)); !errors.Is(err, push.ErrToken) {
		t.Errorf("after its end: %v", err)
	}
	if issuer := idms.Issuer("nobody"); issuer != "" {
		t.Errorf("issuer %q", issuer)
	}
}

func TestTokensThatAreNoGoodAreRefused(t *testing.T) {
	now, twice := time.Now(), random()
	for name, tokens := range map[string][]push.Token{
		"valid for too long": {ending(random(), now.Add(92*day))},
		"listed twice":       {ending(twice, now.Add(day)), ending(twice, now.Add(2*day))},
	} {
		if _, err := push.New([]push.Connection{{ID: "staff", Tokens: tokens}}, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAnAdministratorHearsThatTheLastTokenEnds(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	until := func(date int) push.Token { return ending(random(), time.Date(2026, 6, date+1, 0, 0, 0, 0, time.UTC)) }
	for name, test := range map[string]struct {
		tokens []push.Token
		says   string
	}{
		"long valid":            {[]push.Token{until(2), until(28)}, ""},
		"ends soon":             {[]push.Token{until(9), until(2)}, "valid until 2026-06-09; give the IDM a new one"},
		"on the last day":       {[]push.Token{until(1)}, "valid until 2026-06-01; give the IDM a new one"},
		"ended":                 {[]push.Token{ending(random(), now.Add(-day))}, "takes nothing"},
		"ended on the same day": {[]push.Token{ending(random(), now)}, "takes nothing"},
	} {
		err := push.Connection{Tokens: test.tokens}.Ending(now)
		if (err != nil) != (test.says != "") || (err != nil && !strings.Contains(err.Error(), test.says)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
