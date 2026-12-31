// Package identity asks K02 how it stands with people (contract k02.identity.v1).
package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// timeout bounds one question to K02.
const timeout = 2 * time.Second

var (
	// ErrUnclear is wrapped when K02 has answered, but does not say whether the person is there or has left.
	ErrUnclear = errors.New("K02 does not say whether the person has left")
	// ErrUnknown is returned when K02 does not know the person.
	ErrUnknown = errors.New("K02 does not know the person")
)

// Standing is how it stands with a person at K02.
type Standing string

// What K02 can say: the person belongs to the organisation, has left it long enough ago, or has left it
// only recently.
const (
	Present Standing = "present"
	Gone    Standing = "gone"
	Recent  Standing = "recent"
)

// Provider describes K02 for the client that asks for facts.
func Provider(address string) client.Provider {
	provider := tokens.Provider(address)
	provider.Timeout = timeout
	return provider
}

// People asks K02 about people.
type People struct {
	// Calls is a client for Provider.
	Calls *client.Client
}

// facts is what counts here of what K02 says about somebody.
type facts struct {
	Principal wire.Pseudonym `json:"principal"`
	Kind      string         `json:"kind"`
	State     string         `json:"state"`
	// Cut is when K02 took the platform from the person the last time.
	Cut wire.Timestamp `json:"revoked_before"`
}

// Standing returns how it stands with a person now. Long enough ago is before the given time; who came back
// and left again is gone only since then. It is an error when K02 does not say it clearly. No error names
// the person, because errors are logged.
func (p *People) Standing(ctx context.Context, person wire.Pseudonym, before time.Time) (Standing, error) {
	var found facts
	path := map[string]string{"principal": string(person)}
	_, err := p.Calls.Call(ctx, "getFacts", client.Input{Path: path}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return "", ErrUnknown
	}
	if err != nil {
		return "", err
	}
	return found.standing(person, before)
}

// standing reads the answer about a person. Who is suspended has not left: they can come back.
func (f facts) standing(person wire.Pseudonym, before time.Time) (Standing, error) {
	if f.Principal != person || f.Kind != "person" {
		return "", fmt.Errorf("%w: the answer is about somebody else", ErrUnclear)
	}
	switch f.State {
	case "deprovisioned", "erased":
		if f.Cut.IsZero() {
			return "", fmt.Errorf("%w: it does not say since when", ErrUnclear)
		}
		if f.Cut.Before(before) {
			return Gone, nil
		}
		return Recent, nil
	case "active", "suspended":
		return Present, nil
	}
	return "", fmt.Errorf("%w: the state is %.20q", ErrUnclear, f.State)
}
