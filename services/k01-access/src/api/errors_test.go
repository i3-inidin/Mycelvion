package api

import (
	"errors"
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
	gone := Catalogue.New("invalid.connection", problem.WithCause(errors.New("k02 does not have it")))
	for name, each := range map[string]struct {
		form    server.Form
		failure error
		link    string
	}{
		"during a halt":        {notBegun, Catalogue.New("halted.halt"), ""},
		"K02 is away":          {notBegun, Catalogue.New("unavailable.provider"), ""},
		"no such connection":   {notBegun, gone, "/sign-in"},
		"refused":              {notEnded, refused, "/sign-in?connection=partners&amp;fresh=true"},
		"away on the way":      {notEnded, away, "/sign-in?connection=partners"},
		"gone meanwhile":       {notEnded, unfinished(gone, came), "/sign-in"},
		"without a name":       {notEnded, unfinished(signin.ErrStale, signin.Next{}), "/sign-in"},
		"not looked at so far": {notEnded, Catalogue.New("halted.halt"), "/sign-in"},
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
