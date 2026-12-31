// What the stand-in for K02 knows about people: their subject at an IDM, and whether they still have
// a session.

package trusttest

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// assertionLife is how long a user assertion of the stand-in is good for.
const assertionLife = 5 * time.Minute

// subject is a person as an IDM names them.
type subject struct{ idm, name string }

// Know makes a person known by the subject at an IDM connection.
func (i *Issuer) Know(idm, name string, person wire.Pseudonym) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.people[subject{idm, name}] = person
}

// EndSession ends the live session of a person: there is no user assertion for them any more.
func (i *Issuer) EndSession(person wire.Pseudonym) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.ended = append(i.ended, person)
}

// resolvePeople answers with the people that are known; all others are missing.
func (i *Issuer) resolvePeople(_ context.Context, request *server.Request) (*server.Answer, error) {
	var asked struct {
		IDM      string   `json:"idm"`
		Subjects []string `json:"subjects"`
	}
	if err := request.Decode(&asked); err != nil {
		return nil, err
	}
	type found struct {
		Subject string         `json:"subject"`
		Person  wire.Pseudonym `json:"person"`
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.failure != "" {
		return nil, i.catalogue.New("halted.provider")
	}
	people := []found{}
	for _, name := range asked.Subjects {
		if person, known := i.people[subject{asked.IDM, name}]; known {
			people = append(people, found{name, person})
		}
	}
	return server.JSON(http.StatusOK, map[string]any{"people": people}), nil
}

// releaseUserAssertion answers for a person with a session with a text that names them.
func (i *Issuer) releaseUserAssertion(_ context.Context, request *server.Request) (*server.Answer, error) {
	person := request.Call.Token.Subject
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.failure != "" {
		return nil, i.catalogue.New("halted.provider")
	}
	if slices.Contains(i.ended, person) {
		return nil, i.catalogue.New("forbidden.denied", problem.WithDetail("no live session"))
	}
	return server.JSON(http.StatusOK, map[string]any{
		"assertion": "session of " + string(person), "expires": wire.At(time.Now().Add(assertionLife)),
	}), nil
}
