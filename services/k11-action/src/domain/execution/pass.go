// What an action token has to say (K11 LLD 4; contract k19.action-token-claims.v1).

package execution

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// Pass is what an action token says. Whoever returns one has checked its signature.
type Pass struct {
	ID          wire.ID
	Declaration wire.ID
	Subject     wire.Pseudonym
	Acting      wire.Pseudonym
	// Key is the thumbprint of the key that the runtime of the agent has to have.
	Key     string
	Action  string
	Tool    string
	Target  string
	Params  wire.Hash
	Expires time.Time
}

// differs returns the first thing in which a token is not the one that K19 has given for a declaration, or
// not one for who shows it; empty when it is the right one. Whether the token still counts, only K19 knows.
func (p Pass) differs(declared declaration.Declaration, shown *callctx.Token, now time.Time) string {
	for _, each := range []struct {
		name string
		same bool
	}{
		{"ID", p.ID == declared.Token.ID},
		{"declaration", p.Declaration == declared.ID},
		{"person", p.Subject == declared.Principal},
		{"agent", p.Acting == declared.Acting},
		{"key", p.Key == shown.Confirmation.Thumbprint},
		{"action", p.Action == declared.Action},
		{"tool", p.Tool == declared.Tool},
		{"target", p.Target == declared.Target},
		{"parameters", p.Params == declared.Params},
		{"time", now.Before(p.Expires)},
	} {
		if !each.same {
			return each.name
		}
	}
	return ""
}
