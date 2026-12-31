package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

func TestThereAreWordsForEveryError(t *testing.T) {
	for _, entry := range Catalogue.Entries() {
		if found := messages[entry.PersonMessage]; found.German == "" || found.English == "" {
			t.Errorf("a person who meets %s reads %+v", entry.Code, found)
		}
	}
}

func TestAnotherTryGoesOverTheSameConnectionIfThereIsOne(t *testing.T) {
	came := signin.Next{Connection: "partners"}
	refused, away := unfinished(signin.ErrRefused, came), unfinished(signin.ErrAway, came)
	ours := notBegun(asked("same-origin"))
	gone := Catalogue.New("invalid.connection", problem.WithCause(errors.New("k02 does not have it")))
	for name, each := range map[string]struct {
		form    server.Form
		failure error
		link    string
	}{
		"K02 is halted":        {ours, Catalogue.New("halted.provider"), ""},
		"K02 is away":          {ours, Catalogue.New("unavailable.provider"), ""},
		"no such connection":   {ours, gone, "/sign-in"},
		"refused":              {notEnded, refused, "/sign-in?connection=partners&amp;fresh=true"},
		"away on the way":      {notEnded, away, "/sign-in?connection=partners"},
		"gone meanwhile":       {notEnded, unfinished(gone, came), "/sign-in"},
		"without a name":       {notEnded, unfinished(signin.ErrStale, signin.Next{}), "/sign-in"},
		"not looked at so far": {notEnded, Catalogue.New("unavailable.overloaded"), "/sign-in"},
	} {
		failure, _ := problem.As(each.failure)
		if text := string(each.form(failure).Raw); !strings.Contains(text, `<a href="`+each.link+`">`) {
			t.Errorf("%s: the link does not lead to %q:\n%s", name, each.link, text)
		}
	}
	if !errors.Is(away, signin.ErrAway) || !strings.Contains(away.Error(), "partners") {
		t.Errorf("the log says %v", away)
	}
}

// asked returns a request for a sign-in over another connection, from where the browser says; nothing stands
// for a browser that does not say it.
func asked(site string) *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/sign-in?connection=partners&fresh=true&return_to=/messages", nil)
	if site != "" {
		request.Header.Set("Sec-Fetch-Site", site)
	}
	return request
}

// Too many requests are refused before anybody asks where they come from. A click on the page that says so
// comes from K01, and would begin what somebody else has chosen.
func TestThePageOfARefusalBeginsNoSignInOfSomebodyElse(t *testing.T) {
	for _, site := range []string{"cross-site", "same-site", "none", ""} {
		for reason, link := range map[string]string{
			"unavailable.overloaded": `<a href="/?connection=partners">Zur Anwendung`,
			"invalid.request":        `<a href="/">Zur Anwendung`,
		} {
			text := string(notBegun(asked(site))(Catalogue.New(reason)).Raw)
			if !strings.Contains(text, link) || strings.Count(text, "<a ") != 1 {
				t.Errorf("%s from %q: the page does not have %s alone:\n%s", reason, site, link, text)
			}
		}
	}
	if text := string(notBegun(asked(""))(Catalogue.New("invalid.browser")).Raw); strings.Contains(text, "<a ") {
		t.Errorf("the page for a browser that is not supported has a link:\n%s", text)
	}
}
