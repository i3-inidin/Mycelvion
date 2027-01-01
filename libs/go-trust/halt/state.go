// The halt state as K14 sends it, and which calls a halt covers (K14 LLD 2).

package halt

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Scope is what a halt covers.
type Scope string

// The scopes of k14.halt.v1.
const (
	Installation Scope = "installation"
	Area         Scope = "area"
	Agent        Scope = "agent"
	Tool         Scope = "tool"
	ActionType   Scope = "action_type"
	Task         Scope = "task"
	Token        Scope = "token"
	Key          Scope = "key"
	System       Scope = "system"
)

// The effects and phases of k14.halt.v1 that matter to a call.
const (
	Stop        = "stop"
	ReadOnly    = "read_only"
	Active      = "active"
	Observation = "observation"
)

// State is the complete halt state at one version.
type State struct {
	Version int64          `json:"version"`
	Issued  wire.Timestamp `json:"issued"`
	Halts   []Halt         `json:"halts"`
}

// Halt is one halt with what is needed to match a call.
type Halt struct {
	ID     wire.ID `json:"id"`
	Scope  Scope   `json:"scope"`
	Target string  `json:"target,omitzero"`
	Effect string  `json:"effect"`
	State  string  `json:"state"`
	// Created is when it was ordered.
	Created wire.Timestamp `json:"created"`
}

// Use names something a call uses and a halt can cover, but the call context does not show: a tool,
// an action type, a key, or the area of a background job.
type Use struct {
	Scope  Scope
	Target string
}

// applies reports whether the halt has an effect on calls that take actions, or on all others. A
// halt in observation lets everything but actions go on (K14 LLD 3.4).
func (h Halt) applies(actions bool) bool {
	switch h.State {
	case Active:
		return actions || h.Effect == Stop
	case Observation:
		return actions
	}
	return false
}

// covers reports whether a call falls under the halt.
func (h Halt) covers(call callctx.Call, uses []Use) bool {
	if h.Scope == Installation || h.Scope == System {
		return true
	}
	if h.Scope == Task && h.Target == string(call.Run) {
		return true
	}
	return coversToken(h, call.Token) || slices.Contains(uses, Use{h.Scope, h.Target})
}

// coversToken reports whether the person or agent behind a call falls under the halt.
func coversToken(h Halt, token *callctx.Token) bool {
	if token == nil {
		return false
	}
	switch h.Scope {
	case Area:
		return h.Target == string(token.Area)
	case Token:
		return h.Target == string(token.ID)
	case Agent:
		for actor := token.Actor; actor != nil; actor = actor.Actor {
			if h.Target == string(actor.Subject) {
				return true
			}
		}
	}
	return false
}
