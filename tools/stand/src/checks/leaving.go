// What somebody still gets who has lost the platform, and what that says.

package checks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
)

// newest has the newest token that K01 could get for somebody. It implements client.Tokens.
type newest struct {
	who *person

	mu   sync.Mutex
	text string
	got  time.Time
}

// Token implements client.Tokens. When K02 gives no new token, K01 still has the last one, and the check
// wants to know what that is worth. Whether K02 gives one is another probe.
func (n *newest) Token(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if time.Since(n.got) > renewing {
		began := time.Now()
		text, _, err := n.who.Token(ctx, call, audience)
		switch {
		case err == nil:
			n.text, n.got = text, began
		case n.text == "":
			return "", nil, err
		}
	}
	return n.text, n.who.key, nil
}

// over reports whether every call has failed for a while.
func (s *series) over(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	refused := false
	for _, each := range s.outcomes {
		if now.Sub(each.ended) > calm {
			continue
		}
		if each.err == nil {
			return false
		}
		refused = true
	}
	return refused
}

// afterLeaving looks at the calls of somebody who has lost the platform within a span. Until then every call
// has to get something, and after the limit none. Whoever is turned away must be refused: a unit that has a
// defect or halts has not noticed anything.
func (s *series) afterLeaving(left span, within time.Duration) finding {
	found := finding{reasons: map[string]int{}}
	worked := false
	for _, each := range s.outcomes {
		switch {
		case each.err == nil:
			worked = worked || each.began.Before(left.from)
			found.last = max(found.last, each.began.Sub(left.until))
			continue
		case each.ended.Before(left.from):
			found.fault("a call fails before: " + reason(each.err))
		case !turnedAway(each.err):
			found.fault("a call is not refused, but fails so: " + reason(each.err))
		}
		found.failed++
		found.reasons[reason(each.err)]++
	}
	switch {
	case !worked:
		found.fault("no call shows that it worked before")
	case found.last > within+slack:
		found.fault("it still works after " + rounded(found.last))
	case found.failed == 0:
		found.fault("no call shows that it does not work any more")
	}
	return found
}

// turnedAway reports whether a call failed because of who made it. The token endpoint answers in the form of OAuth
// and has the problem in it as well. A wrong proof is forbidden too, so there both have to say it.
func turnedAway(err error) bool {
	if received, answered := client.Received(err); answered {
		return forbidden(received)
	}
	var declared *client.Declared
	if !errors.As(err, &declared) || tokens.Refusal(err) != "invalid_grant" {
		return false
	}
	return declared.Problem == nil || forbidden(declared.Problem)
}

// forbidden reports whether a call has ended because somebody may not do something, wherever that was decided.
func forbidden(failure *problem.Problem) bool {
	return strings.Contains(failure.First().Code, ".forbidden.")
}
