// The state with the trust kernel: every connection between two components works.

package checks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

const (
	// useful is how long the stand uses a token again. K02 gives them out for five minutes (K02 LLD 4.2).
	useful = 4 * time.Minute
	// keyContract is the one of the key service. It keeps a journal of its own, because the evidence chain
	// cannot start without it, and so its refusals name no entry (K18 LLD 4.6).
	keyContract = "k18.key-service.v1"
)

// Wired checks that every component gets an answer to every operation it may call, with certificates and
// tokens as in a real installation, and that any other component is refused at the edge of the unit. The
// person behind the calls has no special rights, so most of them end with a refusal. That is an answer
// too: it says that the unit knows its caller, has understood the request and has got a decision. What
// it does with the rights for it, its own tests show.
func Wired(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	if err := stand.Ready(ctx); err != nil {
		return fmt.Errorf("not every unit can do its work:\n%w", err)
	}
	calls := callers{stand: stand, units: units}
	if err := calls.released(ctx); err != nil {
		return err
	}
	signing, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	who, err := calls.signIn(signing, "staff-1")
	if err != nil {
		return fmt.Errorf("the person behind the calls: %w", err)
	}
	from := &relays{callers: calls, who: who, made: map[string]*relay{}}
	found := &answers{unbuilt: map[string]bool{}}
	everyone := slices.DeleteFunc(slices.Clone(units.Units), func(unit installation.Unit) bool {
		return unit.Workload == containers.Authority
	})
	err = (&round{stand: stand, units: units, tokens: from.of, judge: found.judge, person: who.id}).run(ctx, everyone)
	fmt.Printf("%d operations are not built yet: %s\n", len(found.unbuilt),
		strings.Join(slices.Sorted(maps.Keys(found.unbuilt)), ", "))
	return err
}

// answers is the judge of a running platform. It remembers the operations that are not built yet.
type answers struct {
	mu      sync.Mutex
	unbuilt map[string]bool
}

// judge accepts every answer that a unit gives for itself.
func (a *answers) judge(operation *contract.Operation, allowed bool, refusal *problem.Problem) error {
	switch {
	case asksForHealth(operation):
		return told(allowed, refusal)
	case !allowed && refusal == nil:
		return errors.New("the unit does what a stranger wants")
	case !allowed && !refusal.HasReason("forbidden.edge"):
		return fmt.Errorf("the unit does not refuse a stranger as such, but answers with %s", refusal.Code)
	case refusal == nil:
		return nil
	case refusal.HasReason("unavailable.not_built"):
		a.mu.Lock()
		defer a.mu.Unlock()
		a.unbuilt[operation.Contract().Component()+" "+operation.ID] = true
	case allowed && disturbed(refusal) && !namesNoClient(operation, refusal):
		return errors.New("the unit answers with " + known(refusal))
	}
	if operation != nil && operation.Contract().Name == keyContract {
		return nil
	}
	return recorded(refusal)
}

// disturbed reports whether a refusal says that something between the components does not work.
func disturbed(refusal *problem.Problem) bool {
	switch refusal.Class {
	case problem.Halted, problem.Unavailable, problem.Internal:
		return true
	}
	return refusal.HasReason("forbidden.edge") || refusal.HasReason("forbidden.identity") ||
		refusal.HasReason("invalid.context")
}

// namesNoClient reports whether K02 has recognised the component and says only that the shortest request to begin
// a sign-in names a client that this component is not.
func namesNoClient(operation *contract.Operation, refusal *problem.Problem) bool {
	return operation != nil && operation.ID == "pushAuthorization" && refusal.HasReason("forbidden.identity")
}

// recorded checks that a refusal names its entry in the evidence chain if it must have one.
func recorded(refusal *problem.Problem) error {
	component, _, _ := strings.Cut(refusal.Code, ".")
	entry, _ := problem.Shared(component).Entry(refusal.Code)
	if entry.Evidence && refusal.Evidence == nil {
		return fmt.Errorf("%s has no entry in the evidence chain", refusal.Code)
	}
	return nil
}

// relays gives every component tokens for the same person.
type relays struct {
	callers callers
	who     *person

	mu   sync.Mutex
	made map[string]*relay
}

// of returns the source of tokens for a component.
func (r *relays) of(component string) client.Tokens {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.made[component] == nil {
		r.made[component] = &relay{callers: r.callers, who: r.who, name: component, kept: map[string]bound{}}
	}
	return r.made[component]
}

// relay is a component that acts for a person. It implements client.Tokens.
type relay struct {
	callers callers
	who     *person
	name    string

	mu   sync.Mutex
	kept map[string]bound
}

// bound is a token with the key it is bound to.
type bound struct {
	text  string
	key   *jose.LocalSigner
	since time.Time
}

// Token implements client.Tokens. A token serves for several calls.
func (r *relay) Token(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if kept := r.kept[audience]; time.Since(kept.since) < useful {
		return kept.text, kept.key, nil
	}
	text, key, err := r.fetch(ctx, call, audience)
	if err != nil {
		return "", nil, fmt.Errorf("a token of %s for %s: %w", r.name, audience, err)
	}
	r.kept[audience] = bound{text, key, time.Now()}
	return text, key, nil
}

// fetch gets a new token. K01 has the session of the person; everybody else has been called with a token
// and exchanges it for one for the next component (K02 LLD 5.4). When K02 knows of no business between the two, it has
// to refuse that. The unit refuses such a component before it looks at a token, so any one will do then.
func (r *relay) fetch(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error) {
	if r.name == entrance {
		return r.who.Token(ctx, call, audience)
	}
	component, _, _ := strings.Cut(r.name, "-")
	given, _, err := r.who.Token(ctx, call, component)
	if err != nil {
		return "", nil, err
	}
	own, err := r.callers.holder(ctx, r.name)
	if err != nil {
		return "", nil, err
	}
	text, _, err := own.ask(ctx, url.Values{
		"grant_type": {furtherGrant}, "audience": {audience},
		"subject_token": {given}, "subject_token_type": {accessType},
	})
	if r.callers.stand.GivesTokens(r.name, audience) {
		return text, own.key, err
	}
	switch {
	case err == nil:
		return "", nil, errors.New("K02 gives it, although it knows of no business between the two")
	case tokens.Refusal(err) != "invalid_target":
		return "", nil, err
	}
	return given, r.who.key, nil
}
