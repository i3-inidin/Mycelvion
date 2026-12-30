// Package halts asks the halt state of K14 whether a question may be decided.
package halts

import (
	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
)

// State is the halt state the unit follows. It implements decision.Halts.
type State struct {
	Follower *halt.Follower
}

// Check returns the halt that covers the call or one of the action types.
func (s State) Check(call callctx.Call, actionTypes ...string) error {
	uses := make([]halt.Use, len(actionTypes))
	for index, each := range actionTypes {
		uses[index] = halt.Use{Scope: halt.ActionType, Target: each}
	}
	if halted := s.Follower.CheckUse(call, uses...); halted != nil {
		return halted
	}
	return nil
}
