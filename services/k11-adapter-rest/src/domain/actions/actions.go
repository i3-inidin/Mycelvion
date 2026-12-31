// Package actions turns one decided action into one request of a tool with a REST interface, sends it once and
// says what is known about the outcome (K11 LLD 4.1).
package actions

import (
	"context"
	"encoding/json/jsontext"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Connection says how to reach a tool.
type Connection struct {
	Tool     string `json:"tool"`
	Version  string `json:"version"`
	Endpoint string `json:"endpoint"`
	// Guardian is the name in the certificate of the guardian before the tool.
	Guardian          string `json:"guardian"`
	IdempotencyHeader string `json:"idempotency_header"`
	CorrelationField  string `json:"correlation_field"`
}

// Parameters are the parameters of an action by name, each in its JSON text, so that no number changes.
type Parameters map[string]jsontext.Value

// Planned is what is known of an action before its token is used.
type Planned struct {
	Connection Connection `json:"connection"`
	Action     string     `json:"action"`
	Target     string     `json:"target"`
	// Resource is what the tool calls the target.
	Resource   string     `json:"resource"`
	Parameters Parameters `json:"parameters"`
}

// Decided is an action whose token is used. It is sent at most once.
type Decided struct {
	Planned

	// Bodies are contents beside the parameters.
	Bodies      []jsontext.Value `json:"bodies"`
	Token       string           `json:"token"`
	Receipt     string           `json:"receipt"`
	Correlation wire.ID          `json:"correlation"`
	Key         string           `json:"idempotency_key"`
}

// State is what is known about an action that may have left the unit.
type State string

// The states of an action.
const (
	Done       State = "done"
	Failed     State = "failed"
	Blocked    State = "blocked"
	Unresolved State = "unresolved"
)

// Outcome is the answer to the gateway.
type Outcome struct {
	State State `json:"state"`
	// Status is the status code of the tool, without anything the tool has written.
	Status string `json:"status,omitzero"`
	Block  *Block `json:"block,omitzero"`
}

// Block is what a guardian says about an action that it has stopped.
type Block struct {
	Reason string  `json:"reason"`
	Token  wire.ID `json:"token"`
}

// Request is one request to a tool, in the form of the tool.
type Request struct {
	Method, Path string
	Header       http.Header
	// Body is a JSON object; a request without a body has none.
	Body []byte
}

// Kind says who has answered a request.
type Kind int

const (
	// Lost means that no answer came that says anything, though the request may have arrived.
	Lost Kind = iota
	// Forwarded is an answer of the tool.
	Forwarded
	// Stopped is an answer of the guardian, which has sent nothing to the tool.
	Stopped
)

// Answer is what came back.
type Answer struct {
	Kind Kind
	// Status is that of the tool.
	Status int
	// Problem says why the guardian has stopped the request, and Token names the action token that came with
	// it, if the guardian could read one. Without a problem nobody knows what became of the request.
	Problem *problem.Problem
	Token   wire.ID
	// Cause is the reason of a lost answer, for the log. It never has the address of the request, because that
	// can hold parameters.
	Cause error
}

// Guardians are the ways to the tools. An error means that nothing has left the unit.
type Guardians interface {
	// Routes asks which requests the guardian takes.
	Routes(ctx context.Context, connection Connection) (Routes, error)
	// Send sends a request once.
	Send(ctx context.Context, connection Connection, request Request) (Answer, error)
}

// Credentials has the credentials of the tools.
type Credentials interface {
	Value(ctx context.Context, ref string) (string, error)
	// Refused says that a tool did not take the value.
	Refused(ref string)
}
