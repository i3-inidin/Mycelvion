// Tests of what the stand-in for K02 knows about people.

package trusttest_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

func TestOnlyKnownPeopleAreResolved(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Issuer.Know("main", "subject-1", person)
	calls := kernel.Client("k09-ingest", tokens.Provider(kernel.Issuer.Address), nil)
	var found struct {
		People []struct {
			Subject string `json:"subject"`
			Person  string `json:"person"`
		} `json:"people"`
	}
	asked := client.Input{Body: map[string]any{"idm": "main", "subjects": []string{"subject-1", "subject-2"}}}
	if _, err := calls.Call(servicetest.Run(t), "resolvePeople", asked, &found); err != nil {
		t.Fatal(err)
	}
	if len(found.People) != 1 || found.People[0].Subject != "subject-1" || found.People[0].Person != person {
		t.Errorf("found %+v", found.People)
	}
}

func TestAnEndedSessionGivesNoUserAssertion(t *testing.T) {
	kernel := trusttest.New(t)
	session := kernel.Issuer.Session(callctx.Token{Subject: person})
	calls := kernel.Client("k09", tokens.Provider(kernel.Issuer.Address), session)
	release := func() error {
		input := client.Input{Body: map[string]any{"idm": "main"}}
		_, err := calls.Call(servicetest.Run(t), "releaseUserAssertion", input, nil)
		return err
	}
	if err := release(); err != nil {
		t.Errorf("with a session: %v", err)
	}
	kernel.Issuer.EndSession(person)
	if found, isProblem := problem.As(release()); !isProblem || found.Code != "k09.forbidden.denied" {
		t.Errorf("without a session: %v", found)
	}
}
