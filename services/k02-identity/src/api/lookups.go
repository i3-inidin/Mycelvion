// The people whom a source of knowledge names by their identifiers at an IDM (K02 LLD 3.1; operation
// resolvePeople).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Known finds people by what their IDM calls them.
type Known interface {
	// Known returns the pseudonyms by the subjects at an issuer. Whom K02 does not know is missing.
	Known(ctx context.Context, issuer string, subjects []string) (map[string]wire.Pseudonym, error)
}

// Lookups returns the handler with which K09 finds the people that a source names. The issuers are those
// of the configured connections, by their identifiers.
func Lookups(issuers map[string]string, people Known) server.Handlers {
	return server.Handlers{
		"resolvePeople": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			var asked struct {
				IDM      string   `json:"idm"`
				Subjects []string `json:"subjects"`
			}
			if err := request.Decode(&asked); err != nil {
				return nil, err
			}
			issuer, configured := issuers[asked.IDM]
			if !configured {
				return nil, Catalogue.New("invalid.not_found", problem.WithDetail("no connection has this identifier"))
			}
			known, err := people.Known(ctx, issuer, asked.Subjects)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, map[string]any{"people": found(asked.Subjects, known)}), nil
		},
	}
}

// somebody ties an identifier at an IDM to a pseudonym.
type somebody struct {
	Subject string         `json:"subject"`
	Person  wire.Pseudonym `json:"person"`
}

// found returns those who are known, in the order of the question.
func found(subjects []string, known map[string]wire.Pseudonym) []somebody {
	people := []somebody{}
	for _, subject := range subjects {
		if person, is := known[subject]; is {
			people = append(people, somebody{subject, person})
		}
	}
	return people
}
