// The two people who may halt the whole installation (K14 LLD 3).

package checks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// justice is what the two give as their reason when they release a halt.
const justice = "The stand has seen what it wanted to see."

// officers are the two people who halt the installation and release it again.
type officers struct {
	callers
	first, second *person
	// waits is how long an order may be refused because something halts or is missing, and taken when the first one
	// was accepted. Without a time, the first refusal is the answer.
	waits time.Duration
	taken time.Time
}

// officers signs in the two people of the group that may halt the installation.
func (c callers) officers(ctx context.Context) (*officers, error) {
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	first, firstErr := c.signIn(ctx, "halt-installation-1")
	second, secondErr := c.signIn(ctx, "halt-installation-2")
	return &officers{callers: c, first: first, second: second}, errors.Join(firstErr, secondErr)
}

// call lets one of the officers do something at K14 and returns the halt that it is about. Whoever confirms
// or releases a halt looks at it first and says which revision they have seen.
func (o *officers) call(
	ctx context.Context, who *person, operation string, id wire.ID, body map[string]any,
) (found wire.ID, state string, err error) {
	err = patiently(ctx, o.waits, func() (err error) {
		found, state, err = o.ask(ctx, who, operation, id, body)
		return err
	})
	if err == nil && o.taken.IsZero() {
		o.taken = time.Now()
	}
	return found, state, err
}

// ask sends what call is about, one time.
func (o *officers) ask(
	ctx context.Context, who *person, operation string, id wire.ID, body map[string]any,
) (wire.ID, string, error) {
	calls, err := o.client(ctx, entrance, haltContract, who)
	if err != nil {
		return "", "", err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	ctx, end = who.behind(ctx)
	defer end()
	var found struct {
		ID       wire.ID `json:"id"`
		State    string  `json:"state"`
		Revision int     `json:"revision"`
	}
	said := map[string]any{}
	maps.Copy(said, body)
	input := client.Input{Body: said}
	if id != "" {
		input.Path = map[string]string{"halt": string(id)}
		if _, err := calls.Call(ctx, "getHalt", client.Input{Path: input.Path}, &found); err != nil {
			return "", "", fmt.Errorf("look at the halt: %w", err)
		}
		said["revision"] = found.Revision
	} else {
		input.Header = http.Header{"Idempotency-Key": {string(wire.NewID())}}
	}
	_, err = calls.Call(ctx, operation, input, &found)
	return found.ID, found.State, err
}

// inState checks what has become of a halt.
func inState(state, wanted string, err error) error {
	if err == nil && state != wanted {
		return fmt.Errorf("its state is %s and not %s", state, wanted)
	}
	return err
}

// order returns the message that halts the installation. With a reference to a review one person is enough.
func order(review string) map[string]any {
	body := map[string]any{"scope": "installation", "effect": "stop", "reason": map[string]string{"code": "test"}}
	if review != "" {
		body["review_ref"] = review
	}
	return body
}

// halt lets both officers halt the installation. One of them alone cannot.
func (o *officers) halt(ctx context.Context) (wire.ID, error) {
	id, state, err := o.call(ctx, o.first, "orderHalt", "", order(""))
	if err := inState(state, "pending", err); err != nil {
		return "", fmt.Errorf("a halt of the installation by one person: %w", err)
	}
	_, _, err = o.call(ctx, o.first, "confirmHalt", id, nil)
	if err := expected(err, "k14.conflict.same_person"); err != nil {
		return "", fmt.Errorf("the same person confirms the halt: %w", err)
	}
	_, state, err = o.call(ctx, o.second, "confirmHalt", id, nil)
	if err := inState(state, "active", err); err != nil {
		return "", fmt.Errorf("a halt that a second person has confirmed: %w", err)
	}
	return id, nil
}

// release ends a halt with both officers and waits until every unit works again.
func (o *officers) release(ctx context.Context, id wire.ID, gates []gate) error {
	body := map[string]any{"justification": justice, "observation_minutes": 1}
	_, state, err := o.call(ctx, o.first, "releaseHalt", id, body)
	if err := inState(state, "active", err); err != nil {
		return fmt.Errorf("a halt of the installation that one person wants to release: %w", err)
	}
	_, _, err = o.call(ctx, o.first, "releaseHalt", id, body)
	if err := expected(err, "k14.conflict.same_person"); err != nil {
		return fmt.Errorf("the same person releases the halt: %w", err)
	}
	_, state, err = o.call(ctx, o.second, "releaseHalt", id, body)
	if err := inState(state, "observation", err); err != nil {
		return fmt.Errorf("a halt that both have released: %w", err)
	}
	if err := o.released(ctx); err != nil {
		return err
	}
	return until(ctx, 10*time.Second, func() error {
		var still []error
		for _, each := range gates {
			if halted, err := each.stopped(ctx); halted || err != nil {
				fault := fmt.Errorf("%s is still halted at %s", each.unit.Workload, each)
				still = append(still, errors.Join(fault, err))
			}
		}
		return errors.Join(still...)
	})
}
