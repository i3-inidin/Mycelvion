// Package identity asks K02 to which groups people belong (K16 LLD 3.1; contract k02.identity.v1).
package identity

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// timeout bounds one question to K02. Everybody who waits for the answer halts then.
	timeout = 2 * time.Second
	// maxKnown bounds the memory. With more people at a time K02 is asked more often.
	maxKnown = 20_000
)

// Provider describes K02 for the client that asks for facts.
func Provider(address string) client.Provider {
	provider := tokens.Provider(address)
	provider.Timeout = timeout
	return provider
}

// Groups knows to which groups people belong, from K02 or from its last answer for as long as K02
// allows to use that again.
type Groups struct {
	calls     *client.Client
	catalogue *problem.Catalogue

	mu    sync.Mutex
	known map[wire.Pseudonym]*answer
}

// answer is an answer of K02, or a question that is under way. After done is closed nobody changes it.
type answer struct {
	done   chan struct{}
	groups []string
	err    error
	// until is when the answer is over; it is zero as long as K02 is being asked.
	until time.Time
}

// NewGroups returns the groups that K02 knows. The client is one for Provider.
func NewGroups(calls *client.Client, catalogue *problem.Catalogue) *Groups {
	return &Groups{calls: calls, catalogue: catalogue, known: map[wire.Pseudonym]*answer{}}
}

// Of returns the groups of a person. Questions about the same person at the same time are asked once.
func (g *Groups) Of(ctx context.Context, person wire.Pseudonym) ([]string, error) {
	found := g.find(ctx, person)
	select {
	case <-found.done:
		return found.groups, found.err
	case <-ctx.Done():
		return nil, g.catalogue.New("unavailable.deadline", problem.WithCause(ctx.Err()))
	}
}

// find returns the answer about a person that is still good, or asks K02 for one.
func (g *Groups) find(ctx context.Context, person wire.Pseudonym) *answer {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if found, known := g.known[person]; known && (found.until.IsZero() || now.Before(found.until)) {
		return found
	}
	if len(g.known) >= maxKnown {
		g.makeRoom(now)
	}
	asked := &answer{done: make(chan struct{})}
	g.known[person] = asked
	// Others may wait for the same answer, so the question does not end with the call that asks first.
	go g.ask(context.WithoutCancel(ctx), person, asked)
	return asked
}

// ask asks K02 and wakes everybody who waits. A failure is not kept: the next question asks again.
func (g *Groups) ask(ctx context.Context, person wire.Pseudonym, asked *answer) {
	began := time.Now()
	groups, age, err := g.fetch(ctx, person)
	g.mu.Lock()
	defer g.mu.Unlock()
	asked.groups, asked.err, asked.until = groups, err, began.Add(age)
	if err != nil && g.known[person] == asked {
		delete(g.known, person)
	}
	close(asked.done)
}

// fetch asks K02 about a person, on K16's own account in the run of the call.
func (g *Groups) fetch(ctx context.Context, person wire.Pseudonym) ([]string, time.Duration, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Deadline = nil, time.Time{}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var facts struct {
		Principal wire.Pseudonym `json:"principal"`
		Groups    []string       `json:"groups"`
	}
	path := map[string]string{"principal": string(person)}
	output, err := g.calls.Call(ctx, "getFacts", client.Input{Path: path}, &facts)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil, 0, g.catalogue.New("forbidden.denied",
			problem.WithCause(fmt.Errorf("k02 does not know %s, who has a token", person)))
	}
	if err != nil {
		return nil, 0, err
	}
	if facts.Principal != person {
		return nil, 0, g.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("k02 answered about %s instead of %s", facts.Principal, person)))
	}
	return facts.Groups, maxAge(output.Header), nil
}

// maxAge returns how long an answer may be used again. K02 says so; without a word about it that is
// not at all.
func maxAge(header http.Header) time.Duration {
	for directive := range strings.SplitSeq(header.Get("Cache-Control"), ",") {
		text, named := strings.CutPrefix(strings.TrimSpace(directive), "max-age=")
		if seconds, err := strconv.ParseInt(text, 10, 32); named && err == nil {
			return time.Duration(seconds) * time.Second
		}
	}
	return 0
}

// makeRoom removes the answers that are over. If that is not enough, all others go too, because K02
// can be asked again; who waits for one of them gets it all the same.
func (g *Groups) makeRoom(now time.Time) {
	for person, each := range g.known {
		if !each.until.IsZero() && now.After(each.until) {
			delete(g.known, person)
		}
	}
	if len(g.known) >= maxKnown {
		clear(g.known)
	}
}
