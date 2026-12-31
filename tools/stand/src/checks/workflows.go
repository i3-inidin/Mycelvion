// The way of a workflow into the platform (K07 LLD 2.1 and 3, K04 LLD 3): somebody registers it at K07, only
// somebody else can admit it at K04, and from then on its owner may start it.

package checks

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	workflowContract = "k07.workflow.v1"
	registryContract = "k04.registry.v1"

	// smallest is a workflow with one task, for which nothing else has to be registered.
	smallest = `name: %s
version: 1.0.0
purpose: act-on-behalf
steps:
  - id: look
    kind: task
    title: Look at the stand
    assignee: { group: staff }
`
)

// workflow is what the check needs of a workflow at K07.
type workflow struct {
	Name    string  `json:"name"`
	Version string  `json:"version"`
	State   string  `json:"state"`
	Entry   wire.ID `json:"registry_entry"`
}

// workflows checks the whole way. Both people may admit what others register, so that only the part of the
// first one in this workflow keeps them from admitting it.
func (c callers) workflows(ctx context.Context) error {
	author, authorErr := c.user(ctx, "registry-admins-1", workflowContract)
	other, otherErr := c.user(ctx, "registry-admins-2", workflowContract)
	if err := errors.Join(authorErr, otherErr); err != nil {
		return err
	}
	made, err := author.registers(ctx, "stand-"+strings.ToLower(rand.Text()))
	if err != nil {
		return err
	}
	if err := author.isOffered(ctx, made, false); err != nil {
		return fmt.Errorf("before the admission: %w", err)
	}
	if err := c.admitted(ctx, author, other, made.Entry); err != nil {
		return err
	}
	if err := errors.Join(author.isOffered(ctx, made, true), other.isOffered(ctx, made, false)); err != nil {
		return fmt.Errorf("after the admission: %w", err)
	}
	fmt.Printf("the workflow %s is admitted, and its owner may start it\n", made.Name)
	return nil
}

// registers registers a new workflow at K07, which asks K04 for its admission.
func (u *user) registers(ctx context.Context, name string) (workflow, error) {
	order := single(nil)
	order.Query = url.Values{"risk_class": {"minimal"}}
	order.Raw, order.MediaType = fmt.Appendf(nil, smallest, name), "application/yaml"
	var made workflow
	err := u.call(ctx, "operations", "registerDefinition", order, &made)
	if err == nil && (made.Name != name || made.State != "proposed" || made.Entry == "") {
		err = fmt.Errorf("K07 has registered %+v, not a proposal for %s", made, name)
	}
	return made, err
}

// isOffered checks whether K07 lets the person start a workflow.
func (u *user) isOffered(ctx context.Context, made workflow, expected bool) error {
	var offered []workflow
	if err := u.call(ctx, "act-on-behalf", "listDefinitions", client.Input{}, &offered); err != nil {
		return err
	}
	if found := has(offered, made); found != expected {
		return fmt.Errorf("K07 offers %s to %s: %t, not %t", made.Name, u.id, found, expected)
	}
	return nil
}

// has reports whether a workflow is offered in its version. Only an admitted one may be.
func has(offered []workflow, made workflow) bool {
	made.State = "admitted"
	return slices.Contains(offered, made)
}

// admitted lets the author try to admit their own workflow, which K04 has to refuse, and then the other one.
func (c callers) admitted(ctx context.Context, author, other *user, entry wire.ID) error {
	own, ownErr := c.at(ctx, author.person, registryContract)
	reviewer, reviewerErr := c.at(ctx, other.person, registryContract)
	if err := errors.Join(ownErr, reviewerErr); err != nil {
		return err
	}
	var open []struct {
		ID wire.ID `json:"id"`
	}
	query := url.Values{"entry": {string(entry)}, "state": {"proposed"}}
	if err := reviewer.call(ctx, "operations", "listAdmissions", client.Input{Query: query}, &open); err != nil {
		return err
	}
	if len(open) != 1 {
		return fmt.Errorf("K04 has %d open admissions of the workflow, not one", len(open))
	}
	if err := expected(own.admits(ctx, open[0].ID), "k04.forbidden.self_admission"); err != nil {
		return fmt.Errorf("the author admits their own workflow: %w", err)
	}
	return reviewer.admits(ctx, open[0].ID)
}

// admits decides at K04 for an admission.
func (u *user) admits(ctx context.Context, admission wire.ID) error {
	decision := single(map[string]string{"decision": "admit", "reason": "The stand needs it."})
	decision.Path = map[string]string{"admission": string(admission)}
	var decided struct {
		State string `json:"state"`
	}
	err := u.call(ctx, "operations", "decideAdmission", decision, &decided)
	if err == nil && decided.State != "admitted" {
		err = fmt.Errorf("after the decision the admission is %s", decided.State)
	}
	return err
}
