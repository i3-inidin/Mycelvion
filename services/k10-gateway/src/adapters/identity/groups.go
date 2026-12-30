// Package identity asks K02 to which groups people belong (K10 LLD 3.1; contract k02.identity.v1).
package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/answers"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// timeout bounds one question. Every call that waits for the answer halts then.
	timeout = 2 * time.Second
	// maxKnown bounds the memory; with more people at a time K02 is asked more often.
	maxKnown = 20_000
)

// Provider describes K02 for the client that asks for facts.
func Provider(address string) client.Provider {
	provider := tokens.Provider(address)
	provider.Timeout = timeout
	return provider
}

// People knows the groups of people, from K02 or from its last answer for as long as K02 allows.
type People struct {
	calls     *client.Client
	catalogue *problem.Catalogue
	kept      *answers.Kept[wire.Pseudonym, []string]
}

// NewPeople returns the people that K02 knows. The client is one for Provider.
func NewPeople(calls *client.Client, catalogue *problem.Catalogue) *People {
	made := &People{calls: calls, catalogue: catalogue}
	made.kept = answers.Keep(maxKnown, catalogue, made.ask)
	return made
}

// Groups implements routing.People.
func (p *People) Groups(ctx context.Context, person wire.Pseudonym) ([]string, error) {
	return p.kept.Of(ctx, person)
}

// ask asks K02 about a person.
func (p *People) ask(ctx context.Context, person wire.Pseudonym) ([]string, time.Duration, error) {
	var facts struct {
		Principal wire.Pseudonym `json:"principal"`
		Groups    []string       `json:"groups"`
	}
	path := map[string]string{"principal": string(person)}
	output, err := p.calls.Call(ctx, "getFacts", client.Input{Path: path}, &facts)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil, 0, p.catalogue.New("forbidden.denied",
			problem.WithCause(fmt.Errorf("k02 does not know %s, who has a token", person)))
	}
	if err != nil {
		return nil, 0, err
	}
	if facts.Principal != person {
		return nil, 0, p.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("k02 answered about %s instead of %s", facts.Principal, person)))
	}
	return facts.Groups, answers.MaxAge(output.Header), nil
}
