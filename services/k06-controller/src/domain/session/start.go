// What is kept with a new session.

package session

import (
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Start is a new session with everything that has to be kept together with it.
type Start struct {
	*Session

	Order  Order
	Places Places
	// Definition is what the brief says about the agent. Its hash is in the session.
	Definition jsontext.Value
	Texts      []Text
}

// Order is the request that starts a session. The same one starts it once.
type Order struct {
	// Key is what the starter has chosen for the request, and Hash is over its content.
	Key  string
	Hash wire.Hash
}

// Places is how many sessions can run at the same time (K06 LLD 2.1 and 5.1). 0 stands for no limit.
type Places struct {
	// Deployment counts all sessions of a deployment.
	Deployment int
	// Area and All count only those that share the sandboxes with this one: those of triggers have
	// their own, and so have tests.
	Area int
	All  int
}

// Text is something that was said in a session, or is known about its task. The session itself has
// only the ID.
type Text struct {
	ID      wire.ID
	Content string
}

// NewText returns a text with an ID of its own.
func NewText(content string) Text {
	return Text{ID: wire.NewID(), Content: content}
}
