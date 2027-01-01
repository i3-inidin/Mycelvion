// The way through the whole trust kernel (ADR-0032, stage 0): somebody who may do something does it,
// somebody else is refused, and every step of both is in the evidence chain under one run.

package checks

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

const (
	catalogueContract  = "k10.model.v1"
	evidenceContract   = "k13.evidence.v1"
	checkpointContract = "k13.checkpoints.v1"

	// confirming bounds how long it may take until a checkpoint has the newest entries: one is signed
	// every minute (K13 LLD 4.1).
	confirming = 2 * time.Minute
)

// What the evidence chain must have about a request, in this order: the sign-in, the tokens for K01, for
// K10 and for its question to K03, the decision, and what came of it.
var (
	signedIn = []string{
		"k02.sign-in success", "k02.token.exchange authorization_code k01 issued",
		"k02.token.exchange token_exchange k10 issued", "k02.token.exchange token_exchange k03 issued",
	}
	done    = append(slices.Clone(signedIn), "f.access model.manage allowed", "k10.catalogue provider added")
	refused = append(slices.Clone(signedIn), "f.access model.manage denied")
	// audited is what an auditor of the area finds of a request that was done. Entries without an area,
	// such as those of K02, belong to nobody's area (K13 LLD 5.1).
	audited = []string{"f.access model.manage allowed", "k10.catalogue provider added"}
)

// telling are the fields that say what happened, by the type of an entry.
var telling = map[string][]string{
	"k02.sign-in":        {"result"},
	"k02.person":         {"change", "source"},
	"k02.token.exchange": {"grant", "audience", "result"},
	"f.access":           {"action", "decision"},
	"k03.decision.batch": {"action", "allowed"},
	"k10.catalogue":      {"object", "change"},

	"f.question":           {"channel"},
	"f.model":              {"result"},
	"f.retrieval.evidence": {"decision"},
	"f.answer":             {"outcome"},

	"h.guardian": {"result", "reason", "check"},
}

// entry is an entry of the evidence chain.
type entry struct {
	Sequence  int64          `json:"sequence"`
	Type      string         `json:"type"`
	Purpose   string         `json:"purpose"`
	Principal wire.Pseudonym `json:"principal"`
	Fields    map[string]any `json:"fields"`
}

// String says what happened.
func (e entry) String() string {
	words := []string{e.Type}
	for _, field := range telling[e.Type] {
		words = append(words, fmt.Sprint(e.Fields[field]))
	}
	return strings.Join(words, " ")
}

// Path checks the way of two people through the trust kernel. K10 is what they want something from: only
// who is in the right group may add a provider of models. As soon as every unit says that it is ready,
// everything of this has to succeed at the first attempt, and so has the way of a workflow. Then the way to a
// tool is tried without a decision, the area gets models, knowledge goes its way, which takes longer, and questions
// get answers from it. Last, a model judges a test of an agent.
func Path(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	if err := stand.Ready(ctx); err != nil {
		return fmt.Errorf("not every unit can do its work:\n%w", err)
	}
	calls := callers{stand: stand, units: units}
	run, err := calls.asked(ctx, "model-admins-1", "")
	if err != nil {
		return fmt.Errorf("somebody who may add a provider: %w", err)
	}
	other, err := calls.asked(ctx, "staff-1", "k10.forbidden.denied")
	if err != nil {
		return fmt.Errorf("somebody who may not add a provider: %w", err)
	}
	last, foundErr := calls.found(ctx, run, done)
	_, otherErr := calls.found(ctx, other, refused)
	return errors.Join(foundErr, otherErr, calls.audited(ctx, run), calls.confirmed(ctx, last),
		calls.workflows(ctx), calls.guarded(ctx), calls.asking(ctx))
}

// asking checks all that a question needs, one after the other. The models come first: what K09 takes in
// without one gets its vectors only much later.
func (c callers) asking(ctx context.Context) error {
	if err := c.equip(ctx); err != nil {
		return fmt.Errorf("the first models: %w", err)
	}
	if err := c.knowledge(ctx); err != nil {
		return err
	}
	return errors.Join(c.answers(ctx), c.judged(ctx))
}

// asked lets somebody sign in and ask for a new provider of models, all in one run, which it returns.
// Without a code K10 has to do it, otherwise it has to refuse with that code.
func (c callers) asked(ctx context.Context, name, code string) (wire.ID, error) {
	call := callctx.NewCall("operations")
	ctx, end := callctx.With(ctx, call)
	defer end()
	who, err := c.signIn(ctx, name)
	if err != nil {
		return call.Run, err
	}
	calls, err := c.client(ctx, entrance, catalogueContract, who)
	if err != nil {
		return call.Run, err
	}
	ctx, end = who.behind(ctx)
	defer end()
	_, err = calls.Call(ctx, "addProvider", client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body: map[string]string{
			"id": "stand-" + strings.ToLower(rand.Text()), "family": "openai-compatible",
			"endpoint": "https://models.example.org/v1", "location": "eu",
		},
	}, nil)
	return call.Run, expected(err, code)
}

// expected compares the end of a call with what it should be: a code of the provider, or no error.
func expected(err error, code string) error {
	if code == "" {
		return err
	}
	refusal, isRefusal := client.Received(err)
	switch {
	case err == nil:
		return fmt.Errorf("the unit did what was asked, not %s", code)
	case !isRefusal || refusal.Code != code:
		return fmt.Errorf("not %s: %w", code, err)
	}
	return nil
}

// found checks what the evidence chain has about a run, whoever wrote it, and returns the number of the
// last entry. Every component reads its own entries.
func (c callers) found(ctx context.Context, run wire.ID, expected []string) (int64, error) {
	entries, err := c.recorded(ctx, run, "k02", "k03", "k10")
	if err != nil {
		return 0, err
	}
	return entries[len(entries)-1].Sequence, compared(run, entries, expected)
}

// recorded returns what some components have written about a run, in its order. There has to be something.
func (c callers) recorded(ctx context.Context, run wire.ID, writers ...string) ([]entry, error) {
	var entries []entry
	for _, writer := range writers {
		calls, err := c.client(ctx, writer, evidenceContract, nil)
		if err != nil {
			return nil, err
		}
		own, err := entriesOf(ctx, calls, run)
		if err != nil {
			return nil, fmt.Errorf("%s reads its entries: %w", writer, err)
		}
		entries = append(entries, own...)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("the evidence chain has nothing about the run %s", run)
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.Sequence, b.Sequence) })
	return entries, nil
}

// audited checks that an auditor finds what happened in the area, and that nobody else does.
func (c callers) audited(ctx context.Context, run wire.ID) error {
	ctx, end := callctx.With(ctx, callctx.NewCall("audit"))
	defer end()
	read := func(name string) ([]entry, error) {
		who, err := c.signIn(ctx, name)
		if err != nil {
			return nil, err
		}
		calls, err := c.client(ctx, entrance, evidenceContract, who)
		if err != nil {
			return nil, err
		}
		ctx, end := who.behind(ctx)
		defer end()
		return entriesOf(ctx, calls, run)
	}
	entries, err := read("auditors-1")
	if err != nil {
		return fmt.Errorf("an auditor reads the evidence chain: %w", err)
	}
	_, err = read("staff-1")
	return errors.Join(compared(run, entries, audited), expected(err, "k13.forbidden.denied"))
}

// entriesOf returns the entries of a run that a caller may see.
func entriesOf(ctx context.Context, calls *client.Client, run wire.ID) ([]entry, error) {
	if _, inRun := callctx.From(ctx); !inRun {
		var end context.CancelFunc
		ctx, end = callctx.With(ctx, callctx.NewCall("audit"))
		defer end()
	}
	query := url.Values{"run": {string(run)}, "limit": {"1000"}}
	var all []entry
	for {
		var page struct {
			Entries []entry `json:"entries"`
			Next    *int64  `json:"next_after"`
		}
		if _, err := calls.Call(ctx, "searchEntries", client.Input{Query: query}, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Entries...)
		if page.Next == nil {
			return all, nil
		}
		query.Set("after", strconv.FormatInt(*page.Next, 10))
	}
}

// compared prints what happened in a run. It returns an error if something expected is missing or in
// another order, or if the entries are about several people.
func compared(run wire.ID, entries []entry, expected []string) error {
	fmt.Printf("run %s\n", run)
	var people []wire.Pseudonym
	missing := expected
	for _, each := range entries {
		fmt.Printf("  %d %s\n", each.Sequence, each)
		if len(missing) > 0 && each.String() == missing[0] {
			missing = missing[1:]
		}
		if each.Principal != "" && !slices.Contains(people, each.Principal) {
			people = append(people, each.Principal)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the evidence chain does not have %q in its place in the run %s", missing[0], run)
	}
	if len(people) != 1 {
		return fmt.Errorf("the run %s is about %d people", run, len(people))
	}
	return nil
}

// confirmed waits until a signed checkpoint has an entry, and until somebody outside has confirmed the
// time of one (K13 LLD 4.2).
func (c callers) confirmed(ctx context.Context, sequence int64) error {
	calls, err := c.client(ctx, "k15", checkpointContract, nil)
	if err != nil {
		return err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	return until(ctx, confirming, func() error {
		var state struct {
			Signing string         `json:"signing"`
			Size    int64          `json:"size"`
			Stamped wire.Timestamp `json:"last_timestamp"`
		}
		if _, err := calls.Call(ctx, "health", client.Input{}, &state); err != nil {
			return err
		}
		if state.Signing != "ready" || state.Size <= sequence || state.Stamped.IsZero() {
			return fmt.Errorf("no confirmed checkpoint has the entry %d: signing is %s, the last one has %d entries, "+
				"the last time stamp is of %s", sequence, state.Signing, state.Size, state.Stamped)
		}
		fmt.Printf("a checkpoint has %d entries; the last time stamp is of %s\n", state.Size, state.Stamped)
		return nil
	})
}
