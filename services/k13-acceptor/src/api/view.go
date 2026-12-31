// Who may read which entries (K13 LLD 5.1).

package api

import (
	"cmp"
	"context"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// ownMemory is the purpose under which people read what their own agents did.
const ownMemory = "personal-memory"

// Decisions decides what the person behind a call may do; it is K03.
type Decisions interface {
	// Require returns nil only when the action is allowed.
	Require(ctx context.Context, question decision.Question) error
}

// view is what a caller sees: a component what its units have written and how an epoch began, a person the
// entries of one area. An empty view shows nothing.
type view struct {
	// component is the source of the unit whose name is the number of the component.
	component string
	area      wire.Area
}

// viewOf returns what a caller sees. The units of a component share its data, so they see what any of them has
// written. A person needs the right to read the evidence of the area they ask about, which is that of their
// token when they name none.
func (a *API) viewOf(ctx context.Context, call callctx.Call, asked wire.Area) (view, error) {
	if call.Token == nil {
		caller := identity.Name{Installation: a.own.Installation, Component: call.Caller}
		caller.Component = caller.Number()
		return view{component: caller.String()}, nil
	}
	if call.Purpose == ownMemory {
		return view{}, Catalogue.New("unavailable.not_built", problem.WithDetail("reading what one's own agents did"))
	}
	area := cmp.Or(asked, call.Token.Area)
	err := a.decisions.Require(ctx, decision.Question{Action: "audit.read", Resource: decision.Resource{
		Type: "AuditScope", ID: string(area), Attributes: map[string]any{"area": area},
	}})
	if err != nil {
		return view{}, err
	}
	return view{area: area}, nil
}

// shows reports whether an entry is in the view.
func (v view) shows(stored entry.Entry) bool {
	if v.component != "" {
		unit, ofComponent := strings.CutPrefix(stored.Source, v.component)
		return ofComponent && (unit == "" || unit[0] == '-') || stored.Type == chain.Beginning
	}
	return v.area != "" && stored.Area == v.area
}
