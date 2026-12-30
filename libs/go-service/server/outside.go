// Calls from outside the platform, from a caller who has no certificate of the installation.

package server

import (
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// Outside says in which context a call from outside runs. It is asked before anything of the request
// but its headers is read, and returns an error when the caller does not prove who they are.
type Outside func(request *http.Request) (callctx.Call, error)

// fromOutside reports whether an operation is called from outside and the unit has said by whom.
// Without that it needs the certificate of a component, as every other operation.
func (p Provided) fromOutside(operation *contract.Operation) bool {
	return p.Outside != nil && operation.Callers() == contract.External
}

// admitFromOutside lets the unit say who is calling. A caller without proof gets no run, so the
// refusal is in the log only: otherwise anybody could fill the evidence chain.
func (s *Server) admitFromOutside(
	r *http.Request, provided Provided, operation *contract.Operation,
) (callctx.Call, *problem.Problem) {
	call, err := provided.Outside(r)
	if err != nil {
		return callctx.Call{}, s.settings.Catalogue.New("forbidden.identity", problem.WithCause(err))
	}
	return call, s.checkHalt(provided, operation, call)
}
