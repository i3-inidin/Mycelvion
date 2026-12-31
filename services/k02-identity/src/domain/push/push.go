// Package push knows the IDMs that push their people over SCIM, and how they prove themselves (K02 LLD
// 6.1). The token itself is at the IDM only; K02 has its hash.
package push

import (
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	day = 24 * time.Hour
	// longest is how many days ahead the last day of a token may be.
	longest = 90 * day
	// early is how long before the end of the last token an administrator hears of it.
	early = 14 * day
	// shortest is the length of 256 random bits in base64, the shortest usual form.
	shortest = 43
)

// ErrToken says that a request does not come from an IDM that may push.
var ErrToken = errors.New("no valid token of an IDM connection")

// Connection is an IDM that pushes.
type Connection struct {
	ID, Issuer string
	Tokens     []Token
}

// Token is what K02 knows about a bearer token.
type Token struct {
	Hash wire.Hash
	// End is the first moment at which the token is not valid any more.
	End time.Time
}

// Connections are the IDMs of an installation that push.
type Connections struct {
	all    []Connection
	tokens map[wire.Hash]owned
}

// owned is a token with the connection it belongs to.
type owned struct {
	connection Connection
	end        time.Time
}

// New checks connections and returns them. A token that is valid for too long is refused at the start,
// and not first when somebody has found it.
func New(all []Connection, now time.Time) (*Connections, error) {
	made := &Connections{all: all, tokens: map[wire.Hash]owned{}}
	for _, connection := range all {
		for _, token := range connection.Tokens {
			if token.End.Sub(now) > longest+day {
				return nil, fmt.Errorf("connection %q has a token that is valid for more than 90 days", connection.ID)
			}
			if _, twice := made.tokens[token.Hash]; twice {
				return nil, fmt.Errorf("connection %q has a token that is listed twice", connection.ID)
			}
			made.tokens[token.Hash] = owned{connection, token.End}
		}
	}
	return made, nil
}

// All returns the connections.
func (c *Connections) All() []Connection {
	return c.all
}

// Of returns the connection to which a token belongs at a time.
func (c *Connections) Of(token string, now time.Time) (Connection, error) {
	if len(token) < shortest {
		return Connection{}, ErrToken
	}
	found, known := c.tokens[wire.SHA256([]byte(token))]
	if !known {
		return Connection{}, ErrToken
	}
	if !now.Before(found.end) {
		return Connection{}, fmt.Errorf("the token of %q has ended: %w", found.connection.ID, ErrToken)
	}
	return found.connection, nil
}

// Issuer returns the issuer of a connection by its name.
func (c *Connections) Issuer(id string) string {
	for _, connection := range c.all {
		if connection.ID == id {
			return connection.Issuer
		}
	}
	return ""
}

// Ending returns nil as long as the last token of a connection is valid for long enough. The error says
// what an administrator has to do.
func (c Connection) Ending(now time.Time) error {
	var last time.Time
	for _, token := range c.Tokens {
		if token.End.After(last) {
			last = token.End
		}
	}
	date := last.Add(-day).UTC().Format(time.DateOnly)
	switch {
	case !now.Before(last):
		return fmt.Errorf("the last token was valid until %s; K02 takes nothing from the IDM any more", date)
	case last.Sub(now) < early:
		return fmt.Errorf("the last token is valid until %s; give the IDM a new one", date)
	}
	return nil
}
