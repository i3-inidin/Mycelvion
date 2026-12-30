// Legal holds: what a component asks K17 before it deletes data of a person (K17 LLD 3.1).

package privacy

import (
	"context"
	"fmt"
	"net/url"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Holds asks K17 whether a legal hold keeps what the component has about a person.
type Holds struct {
	component string
	calls     *client.Client
}

// NewHolds returns the way of a workload to the legal holds; the client is one for Provider. A unit
// that only deletes at the end of retention needs nothing else of this library.
func NewHolds(workload string, calls *client.Client) (*Holds, error) {
	holder, known := holders.Find(workload)
	if !known {
		return nil, fmt.Errorf("%s is not in the registry of the holders of personal data", workload)
	}
	return &Holds{holder.Component, calls}, nil
}

// Keep reports whether the data has to stay. The component asks immediately before every deletion and
// keeps the answer for no other one. After an error it deletes nothing.
func (h *Holds) Keep(ctx context.Context, person wire.Pseudonym) (bool, error) {
	ctx, cancel := account(ctx)
	defer cancel()
	var found []struct {
		Holders []string `json:"holders"`
	}
	query := url.Values{"pseudonym": {string(person)}}
	if _, err := h.calls.Call(ctx, "checkLegalHolds", client.Input{Query: query}, &found); err != nil {
		return false, err
	}
	for _, each := range found {
		if slices.Contains(each.Holders, h.component) {
			return true, nil
		}
	}
	return false, nil
}

// account returns the context of a call to K17: on the component's own account and for the one purpose
// of the holders, in the run that is under way.
func account(ctx context.Context) (context.Context, context.CancelFunc) {
	call, inRun := callctx.From(ctx)
	if !inRun {
		call = callctx.NewCall(Purpose)
	}
	call.Purpose, call.Token = Purpose, nil
	return callctx.With(ctx, call)
}
