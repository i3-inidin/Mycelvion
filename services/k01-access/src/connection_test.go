// Over which connection to an IDM a person signs in, as their browser sees it.

package main

import (
	"html"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// linkToSignIn returns where the link of an error page leads.
func linkToSignIn(t *testing.T, page string) string {
	t.Helper()
	_, rest, found := strings.Cut(page, `<a href="`)
	address, _, _ := strings.Cut(rest, `"`)
	if !found {
		t.Fatalf("there is no link in\n%s", page)
	}
	return html.UnescapeString(address)
}

// signedInOver signs a person in at an address, and expects the connection that K01 names afterwards.
func (e *entrance) signedInOver(address, connection string) {
	e.t.Helper()
	e.kernel.Issuer.Visit(trusttest.Visitor{Person: person})
	e.open(http.MethodGet, address)
	status, found := e.ask(http.MethodGet, "/web/v1/session", "")
	if status != http.StatusOK || found.Connection != connection {
		e.t.Errorf("after %s: status %d, the connection is %q", address, status, found.Connection)
	}
}

func TestAWrongLinkLeavesNothingBehind(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Fail("invalid_request")
	_, text := entrance.open(http.MethodGet, "/sign-in?connection=partnres")
	entrance.kernel.Issuer.Fail("")
	if link := linkToSignIn(t, text); link != "/sign-in" {
		t.Errorf("the link leads to %q", link)
	}
	entrance.signedInOver("/sign-in", "")
}

func TestASessionKnowsTheConnectionOfItsSignIn(t *testing.T) {
	entrance := enter(t, nil)
	for failure, expected := range map[string]string{
		"access_denied": "/sign-in?connection=partners&fresh=true",
		"server_error":  "/sign-in?connection=partners",
	} {
		entrance.kernel.Issuer.Visit(trusttest.Visitor{Failure: failure})
		_, text := entrance.open(http.MethodGet, "/sign-in?connection=partners")
		if link := linkToSignIn(t, text); link != expected {
			t.Errorf("%s: the link leads to %q", failure, link)
		}
		entrance.signedInOver(expected, "partners")
		// Whoever signs in anew without a name has a session without one, whatever was there before.
		entrance.signedInOver("/sign-in", "")
	}
}
