// Tests of what K02 does not take from an IDM (K02 LLD part 4, 1).

package idm_test

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// claim lets the IDM say something else in the id_token, header does so in its header and metadata in
// what the IDM says about itself.
func claim(name string, value any) idmtest.Fault {
	return idmtest.Fault{Claims: func(said map[string]any) { said[name] = value }}
}

func header(name string, value any) idmtest.Fault {
	return idmtest.Fault{Header: func(said map[string]any) { said[name] = value }}
}

func metadata(name string, value any) idmtest.Fault {
	return idmtest.Fault{Metadata: func(said map[string]any) { said[name] = value }}
}

func TestAnAnswerThatDoesNotFitIsRefused(t *testing.T) {
	t.Parallel()
	there, own := idmtest.New(t), newExternal(t)
	there.Register(own.client(t))
	there.SignIn(ada, 0)
	connection := connect(t, settings(there.Address, there.Anchor), own)
	await(t, connection, "")
	hour := time.Now().Add(time.Hour).Unix()
	for name, each := range map[string]struct {
		reason signin.Reason
		fault  idmtest.Fault
	}{
		"another issuer":       {signin.BadToken, claim("iss", "https://idm.example.com")},
		"another client":       {signin.BadToken, claim("aud", "wiki")},
		"two clients":          {signin.BadToken, claim("aud", []string{clientID, "wiki"})},
		"for somebody else":    {signin.BadToken, claim("azp", "wiki")},
		"another attempt":      {signin.BadToken, claim("nonce", "n")},
		"expired":              {signin.BadToken, claim("exp", time.Now().Add(-time.Minute).Unix())},
		"from the future":      {signin.BadToken, claim("iat", hour)},
		"not valid yet":        {signin.BadToken, claim("nbf", hour)},
		"no time of sign-in":   {signin.SignInTime, claim("auth_time", 0)},
		"sign-in to come":      {signin.SignInTime, claim("auth_time", hour)},
		"nobody":               {signin.NoSubject, claim("sub", "")},
		"a number as subject":  {signin.NoSubject, claim("sub", 7)},
		"groups are no list":   {signin.BadGroups, claim("groups", "g-staff")},
		"groups are elsewhere": {signin.BadGroups, claim("_claim_names", map[string]string{"groups": "src1"})},
		"another kind":         {signin.BadToken, header("typ", "at+jwt")},
		"an extension":         {signin.BadToken, header("crit", []string{"b64"})},
		"no algorithm":         {signin.BadToken, header("alg", "none")},
		"another algorithm":    {signin.BadToken, header("alg", "HS256")},
		"an unknown key":       {signin.BadToken, header("kid", "other")},
		"changed afterwards":   {signin.BadToken, idmtest.Fault{Token: forge}},
		"no token":             {signin.BadToken, idmtest.Fault{Token: func(string) string { return "" }}},
	} {
		t.Run(name, func(t *testing.T) {
			there.Say(each.fault)
			_, err := visit(t, there, connection, attempt())
			refused(t, err, each.reason)
		})
	}
	there.Say(idmtest.Fault{})
	if _, err := visit(t, there, connection, attempt()); err != nil {
		t.Errorf("without a fault: %v", err)
	}
	there.SignOut()
	_, err := visit(t, there, connection, attempt())
	refused(t, err, signin.ByIDM)
}

// forge puts other claims under the signature of an id_token.
func forge(text string) string {
	parts := strings.Split(text, ".")
	parts[1] = "e30"
	return strings.Join(parts, ".")
}

func TestTheAnswerOfAnotherIDMIsRefused(t *testing.T) {
	t.Parallel()
	there, own := idmtest.New(t), newExternal(t)
	connection := connect(t, settings(there.Address, there.Anchor), own)
	await(t, connection, "")
	for _, issuer := range []string{"", "https://idm.example.com"} {
		_, err := connection.Complete(t.Context(), attempt(), signin.Answer{Code: "c", Issuer: issuer})
		refused(t, err, signin.OtherIDM)
	}
	_, err := connection.Complete(t.Context(), attempt(), signin.Answer{Code: "c", Issuer: there.Address})
	if !errors.Is(err, signin.ErrNoIDM) || !strings.Contains(err.Error(), "invalid_client") {
		t.Errorf("an IDM that does not know K02 gives %v", err)
	}
}

func TestOverAFaultyConnectionNobodySignsIn(t *testing.T) {
	t.Parallel()
	nowhere := func(said map[string]any) { said["jwks_uri"] = said["jwks_uri"].(string) + "/nothing" }
	for name, each := range map[string]struct {
		words string
		fault idmtest.Fault
	}{
		"another issuer":    {"issuer", metadata("issuer", "https://idm.example.com")},
		"no TLS":            {"no address with https", metadata("token_endpoint", "http://idm.example.com/token")},
		"no keys":           {"status 404", idmtest.Fault{Metadata: nowhere}},
		"no signed proof":   {"private_key_jwt", metadata("token_endpoint_auth_methods_supported", []string{"none"})},
		"another algorithm": {"ES256", metadata("token_endpoint_auth_signing_alg_values_supported", []string{"RS256"})},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			there := idmtest.New(t)
			there.Say(each.fault)
			connection := connect(t, settings(there.Address, there.Anchor), newExternal(t))
			await(t, connection, each.words)
			unreachable(t, connection, there.Address)
			there.Say(idmtest.Fault{})
			await(t, connection, "")
		})
	}
}

func TestAnIDMBehindAnotherAuthorityIsRefused(t *testing.T) {
	t.Parallel()
	there, stranger := idmtest.New(t), idmtest.New(t)
	connection := connect(t, settings(there.Address, stranger.Anchor), newExternal(t))
	await(t, connection, "trust anchor")
	unreachable(t, connection, there.Address)
	for _, anchor := range []string{"", "a certificate", there.Anchor + "and more"} {
		if _, err := idm.Open(settings(there.Address, anchor), newExternal(t), slog.Default()); err == nil {
			t.Errorf("%.20q passes for an anchor", anchor)
		}
	}
}

// unreachable checks that nobody can sign in over a connection.
func unreachable(t *testing.T, connection *idm.Connection, issuer string) {
	t.Helper()
	if _, err := connection.Begin(attempt()); !errors.Is(err, signin.ErrNoIDM) {
		t.Errorf("begin: %v", err)
	}
	answer := signin.Answer{Code: "c", Issuer: issuer}
	if _, err := connection.Complete(t.Context(), attempt(), answer); !errors.Is(err, signin.ErrNoIDM) {
		t.Errorf("complete: %v", err)
	}
}
