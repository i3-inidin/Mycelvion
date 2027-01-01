// What an administrator has to know about the connections to the IDMs (K02 LLD part 4, 3).

package signin

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// remembered is how long trouble stays in the health report. Nobody can say earlier that it is over: what the IDM
// says about one person can be wrong while others sign in.
const remembered = time.Hour

// NeedsAdministrator reports whether the reason is a fault of the connection, so that only an administrator can end
// it. K02 has the answer from the IDM itself, so nobody without an account there can bring one about. OtherIDM is none
// of them: it can also come from a changed address.
func (r *Refusal) NeedsAdministrator() bool {
	return slices.Contains([]Reason{BadToken, BadTime, NoSubject, BadGroups, Unusable}, r.Reason)
}

// troubles keep the last trouble with each connection.
type troubles struct {
	mu   sync.Mutex
	last map[string]trouble
}

// trouble is why a sign-in has failed, without anything about the person.
type trouble struct {
	at     time.Time
	run    wire.ID
	reason string
}

// note keeps why a sign-in has failed, if that is a fault of the connection.
func (t *troubles) note(step *Step, err error) {
	var refusal *Refusal
	reason := ""
	switch {
	case errors.As(err, &refusal) && refusal.NeedsAdministrator():
		reason = "its answer cannot be used: " + string(refusal.Reason)
	case errors.Is(err, ErrNotAccepted):
		reason = ErrNotAccepted.Error()
	default:
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last[step.Connection] = trouble{at: time.Now(), run: step.Run, reason: reason}
}

// Trouble returns nil when no sign-in has failed in the last hour because of a connection. Else it says when the last
// one did, why, and in which run, so that an administrator finds it in the log and in the evidence chain.
func (p *Provider) Trouble(connection string) error {
	p.troubles.mu.Lock()
	defer p.troubles.mu.Unlock()
	last, found := p.troubles.last[connection]
	if !found || time.Since(last.at) >= remembered {
		return nil
	}
	return fmt.Errorf("a sign-in failed at %s in run %s: %s", last.at.UTC().Format(time.RFC3339), last.run, last.reason)
}
