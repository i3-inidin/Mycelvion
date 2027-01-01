// The lower half of the way of an action: from the adapter of K11 over the guardian of K20 to a tool (K11 LLD
// 4.1, K20 LLD 2). Nobody has decided about what the stand sends here, so nothing of it may reach the tool.

package checks

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	toolContract = "k11.tool.v1"

	// deciding is the only component that calls an adapter, carrier the adapter of the tool, and guardian the
	// unit before the tool.
	deciding = "k11"
	carrier  = "k11-adapter-rest"
	guardian = "k20"
	// guardedTool is the ERP system in the configuration of its guardian.
	guardedTool = "erp-payments"

	// untaken is what the adapter says about a request that the guardian has not taken, when its token names
	// nothing that anybody could believe.
	untaken = "k11.unavailable.target"
	// unbelieved is what the guardian writes down about a token that K19 has not signed.
	unbelieved = "h.guardian block token_invalid signature"
)

// guarded checks that the adapter finds the guardian, the tool and its credential, that it refuses a request
// for another place, and that a token that K19 has not signed opens nothing. The stand has the certificate of
// K11 because it runs K11; nothing in a unit knows that it is the stand that calls.
func (c callers) guarded(ctx context.Context) error {
	if err := c.entrusts(ctx); err != nil {
		return fmt.Errorf("the credential of the tool: %w", err)
	}
	// An action is never sent twice, so nobody tries again.
	single := callers{stand: c.stand, units: c.units, single: true}
	calls, err := single.clientOf(ctx, deciding, carrier, c.units.Contract(toolContract), nil)
	if err != nil {
		return err
	}
	name := "stand-" + strings.ToLower(rand.Text()) + ".txt"
	if _, err := ordered(ctx, calls, "checkTool", noteIn(outside.SharedFolder, name)); err != nil {
		return fmt.Errorf("an action that could be sent: %w", err)
	}
	_, err = ordered(ctx, calls, "checkTool", noteIn("another-folder", name))
	if err := expected(err, "k11.invalid.parameters"); err != nil {
		return fmt.Errorf("an action for another place than its target: %w", err)
	}
	action, err := undecided(ctx, name)
	if err != nil {
		return err
	}
	run, err := ordered(ctx, calls, "performAction", action)
	return errors.Join(expected(err, untaken), c.stopped(ctx, run), c.unwritten(ctx, name))
}

// entrusts stores the credential of the tool for its adapter.
func (c callers) entrusts(ctx context.Context) error {
	keeper, keeperErr := c.user(ctx, "secret-admins-1", vaultContract)
	access, accessErr := c.stand.ToolAccess()
	if err := errors.Join(keeperErr, accessErr); err != nil {
		return err
	}
	return keeper.call(ctx, "operations", "putSecretVersion", client.Input{
		Path: map[string]string{"owner": carrier, "name": guardedTool},
		Body: map[string]string{
			"kind": "other", "value": access, "reason": "The stand lets its agents write into the shared folder.",
		},
	}, nil)
}

// noteIn is what K11 tells the adapter about a file for the shared folder (ToolCheck in k11.tool.v1). Location
// is where the parameters say that it belongs.
func noteIn(location, name string) map[string]any {
	return map[string]any{
		"connection": map[string]string{
			"tool": guardedTool, "version": "3.2.0", "endpoint": "https://" + guardian + ":8444",
			"guardian": guardian, "correlation_field": outside.ReferenceHeader,
		},
		"action": "file.write", "target": "files:" + outside.SharedFolder, "resource": outside.SharedFolder,
		"parameters": map[string]string{"location": location, "name": name, "content": "Nobody has allowed this."},
	}
}

// undecided is the same as an action with a token (ToolAction in k11.tool.v1). Everything in it has the right
// form, but the token is signed with a key that the stand has just made.
func undecided(ctx context.Context, name string) (map[string]any, error) {
	correlation := wire.NewID()
	claims, claimsErr := json.Marshal(map[string]any{"jti": correlation, "action": "file.write"})
	key, keyErr := jose.GenerateLocalSigner()
	if err := errors.Join(claimsErr, keyErr); err != nil {
		return nil, err
	}
	signed, err := jose.SignCompact(ctx, key, jose.Header{Type: "mycelvion-action+jwt"}, claims)
	if err != nil {
		return nil, err
	}
	action := noteIn(outside.SharedFolder, name)
	action["execution"], action["correlation"], action["mode"] = wire.NewID(), correlation, "write"
	action["token"], action["receipt"] = signed, rand.Text()
	action["idempotency_key"] = string(wire.NewID()) + "/1"
	return action, nil
}

// ordered calls the adapter as K11 does, in a run of its own, which it returns.
func ordered(ctx context.Context, calls *client.Client, operation string, body any) (wire.ID, error) {
	call := callctx.NewCall("system.tool-call")
	ctx, end := callctx.With(ctx, call)
	defer end()
	_, err := calls.Call(ctx, operation, client.Input{Body: body}, nil)
	return call.Run, err
}

// stopped checks that the evidence chain says why the guardian has stopped the request of a run.
func (c callers) stopped(ctx context.Context, run wire.ID) error {
	entries, err := c.recorded(ctx, run, guardian)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(each entry) bool { return each.String() == unbelieved }) {
		return fmt.Errorf("the evidence chain has %v about the run %s, but not %q", entries, run, unbelieved)
	}
	return nil
}

// unwritten checks at the tool itself that it has no file with this name.
func (c callers) unwritten(ctx context.Context, name string) error {
	files, err := c.stand.SharedFiles(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(files, name) {
		return errors.New("a file that nobody has allowed is in the shared folder")
	}
	fmt.Printf("the guardian has stopped an action without a decision; the shared folder has %d files\n", len(files))
	return nil
}
