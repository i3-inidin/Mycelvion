// Generated sequences: whatever happens in whatever order, no attempt has two tokens, no token is used
// twice, and none leaves after a revocation (guideline 5.7).

package ledger_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// world is a ledger in memory, with everything that can happen to it.
type world struct {
	t      *testing.T
	random *rand.Rand
	name   string

	now    time.Time
	epoch  int64
	number int64
	taken  []revocations.Revocation
	// asked are requests under way that have not reached the ledger yet.
	asked  []ledger.Token
	tokens []ledger.Token
	uses   map[wire.ID]int
}

func TestNoSequenceUsesATokenOrAnAttemptTwice(t *testing.T) {
	left, used := 0, 0
	for seed := range uint64(3000) {
		made := &world{
			t: t, name: fmt.Sprintf("seed %d", seed), now: noon, epoch: epoch, number: 1, uses: map[wire.ID]int{},
			random: rand.New(rand.NewPCG(seed, 1)), //nolint:gosec // a test that can be repeated, no secret
		}
		plans := []wire.ID{wire.NewID(), wire.NewID()}
		for range 60 {
			made.happen(plans)
			made.check()
		}
		for _, each := range made.tokens {
			if each.Left {
				left++
			}
		}
		used += len(made.uses)
	}
	// Otherwise the sequences would prove nothing.
	if left < 3000 || used < 1000 {
		t.Errorf("only %d tokens left K19, and %d were used", left, used)
	}
}

// happen lets one thing happen.
func (w *world) happen(plans []wire.ID) {
	plan := plans[w.random.IntN(len(plans))]
	switch w.random.IntN(12) {
	case 0, 1, 2:
		key := fmt.Sprint(plan, w.random.IntN(4))
		wish := ask(plan, 1+w.random.IntN(2), key)
		wish.Seen, wish.Authorized, wish.SignedIn, wish.Claims.Epoch = w.number, w.now, w.now, w.epoch
		wish.Claims.Expires = w.now.Unix() + 10 + w.random.Int64N(170)
		wish.Reaches = []revocations.Reach{
			{Scope: revocations.Installation}, {Scope: revocations.Plan, Target: string(plan)},
		}
		w.asked = append(w.asked, wish)
	case 3, 4, 5:
		w.admit()
	case 6, 7:
		w.leave()
	case 8, 9:
		w.use()
	case 10:
		w.now = w.now.Add(time.Duration(w.random.IntN(60)) * time.Second)
	case 11:
		w.revoke(plan)
	}
}

// admit lets a request reach the ledger. The adapter refuses one of an earlier epoch.
func (w *world) admit() {
	if len(w.asked) == 0 {
		return
	}
	at := w.random.IntN(len(w.asked))
	wish := w.asked[at]
	w.asked = slices.Delete(w.asked, at, at+1)
	var others []ledger.Token
	for _, each := range w.tokens {
		if each.Claims.Step.Plan == wish.Claims.Step.Plan || each.Request == wish.Request {
			others = append(others, each)
		}
	}
	made, err := ledger.Admit(wish, others, w.now)
	if err != nil || made.Known || wish.Claims.Epoch != w.epoch {
		return
	}
	for index, each := range w.tokens {
		if slices.ContainsFunc(made.Replaced, func(r ledger.Token) bool { return r.Claims.ID == each.Claims.ID }) {
			w.tokens[index] = each.End(revocations.Replaced)
		}
	}
	w.tokens = append(w.tokens, made.Token)
}

// leave signs a token and lets it out.
func (w *world) leave() {
	if len(w.tokens) == 0 {
		return
	}
	at := w.random.IntN(len(w.tokens))
	token := w.tokens[at].Signed(signingKey)
	var reaching []revocations.Revocation
	for _, each := range w.taken {
		if slices.Contains(token.Reaches, each.Reach) {
			reaching = append(reaching, each)
		}
	}
	gone, err := token.Leave(w.epoch, reaching, w.now)
	if err != nil {
		return
	}
	for _, each := range reaching {
		if each.Number > token.Seen {
			w.t.Errorf("%s: a token leaves after a revocation of %s", w.name, each.Reach)
		}
	}
	w.tokens[at] = gone
}

// use uses a token up, sometimes with a wrong hash.
func (w *world) use() {
	if len(w.tokens) == 0 {
		return
	}
	at, hash := w.random.IntN(len(w.tokens)), payment
	if w.random.IntN(4) == 0 {
		hash = wire.SHA256(nil)
	}
	used, err := w.tokens[at].Use(hash, w.now)
	if err != nil {
		return
	}
	if hash != payment || used.Claims.Epoch != w.epoch {
		w.t.Errorf("%s: a token was used with a wrong hash or from an earlier epoch", w.name)
	}
	w.tokens[at] = used
	w.uses[used.Claims.ID]++
}

// revoke ends the tokens of a plan, or all of them with a new epoch.
func (w *world) revoke(plan wire.ID) {
	w.number++
	taken := revocations.Revocation{Number: w.number, Reason: revocations.Halt}
	switch w.random.IntN(3) {
	case 0:
		taken.Reach, taken.Reason = revocations.Reach{Scope: revocations.Installation}, revocations.Restore
		w.epoch = ledger.NextEpoch(w.epoch, 0, w.now)
	default:
		taken.Reach = revocations.Reach{Scope: revocations.Plan, Target: string(plan)}
	}
	w.taken = append(w.taken, taken)
	for index, each := range w.tokens {
		if slices.Contains(each.Reaches, taken.Reach) && taken.Ends(each.Basis) {
			w.tokens[index] = each.End(taken.Reason)
		}
	}
}

// check compares the ledger with what must hold at any time.
func (w *world) check() {
	attempts, usable := map[string]int{}, map[wire.ID]int{}
	for _, each := range w.tokens {
		if !each.Left {
			continue
		}
		step := each.Claims.Step
		attempts[fmt.Sprint(step.Plan, step.Attempt)]++
		if each.Open(w.now) {
			usable[step.Plan]++
		}
	}
	for attempt, count := range attempts {
		if count > 1 {
			w.t.Errorf("%s: attempt %s has %d tokens", w.name, attempt, count)
		}
	}
	for plan, count := range usable {
		if count > 1 {
			w.t.Errorf("%s: %d tokens for a step of plan %s can be used", w.name, count, plan)
		}
	}
	for token, count := range w.uses {
		if count > 1 {
			w.t.Errorf("%s: token %s was used %d times", w.name, token, count)
		}
	}
}
