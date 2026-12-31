package proofs_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/proofs"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/tests/standin"
)

// hurry is the patience of the tests, long enough for a checkpoint that comes at the second look.
var hurry = proofs.Patience{Pause: 10 * time.Millisecond, Most: 20 * time.Second}

// start returns the chain of an installation as the runner sees it, with the stand-in for K13 behind it.
func start(t *testing.T, installation string, patience proofs.Patience) (*proofs.Chain, *standin.Chain) {
	t.Helper()
	kernel, catalogue := trusttest.New(t), servicetest.Catalogue(t, "k15")
	k13 := standin.StartChain(t, kernel)
	return proofs.New(installation, proofs.Sources{
		Checkpoints: kernel.Client("k15", proofs.Checkpoints(k13.Checkpoints), nil),
		Entries:     kernel.Client("k15", proofs.Entries(k13.Entries), nil),
		Keys:        keys.NewService(kernel.Client("k15", keys.Provider(kernel.Vault.Address), nil), catalogue),
	}, patience, catalogue), k13
}

// code returns the code of a problem without its component.
func code(err error) string {
	own, isProblem := problem.As(err)
	if !isProblem {
		return ""
	}
	return strings.TrimPrefix(own.Code, "k15.")
}

func TestEveryEntryInTheSignedTreeIsThere(t *testing.T) {
	chain, k13 := start(t, "test", hurry)
	entries := k13.Add(20)
	k13.Sign()
	if missing, err := chain.Missing(t.Context(), entries); err != nil || len(missing) > 0 {
		t.Errorf("missing are %v, %v", missing, err)
	}
	if missing, err := chain.Missing(t.Context(), nil); err != nil || len(missing) > 0 {
		t.Errorf("of nothing missing are %v, %v", missing, err)
	}
}

func TestAnEntryThatIsNotInTheTreeIsAGap(t *testing.T) {
	chain, k13 := start(t, "test", hurry)
	entries := k13.Add(5)
	k13.SignUntil(5, time.Now().Add(time.Hour))
	other := wire.EvidenceRef{Sequence: 3, Hash: entries[2].Hash}
	never := wire.EvidenceRef{Sequence: 5, Hash: entries[4].Hash}
	missing, err := chain.Missing(t.Context(), []wire.EvidenceRef{entries[0], other, entries[4], never})
	if err != nil || !slices.Equal(missing, []wire.EvidenceRef{other, never}) {
		t.Errorf("missing are %v, %v", missing, err)
	}
	k13.Fail("inclusionProof", "invalid.not_found")
	if missing, err := chain.Missing(t.Context(), entries[:1]); err != nil || len(missing) != 1 {
		t.Errorf("without a proof missing are %v, %v", missing, err)
	}
}

func TestTheNextCheckpointIsWaitedFor(t *testing.T) {
	chain, k13 := start(t, "test", hurry)
	entries, looks := k13.Add(3), 1
	k13.Next(func() {
		// At the first look nothing was signed yet, and at the second one a tree without the last entry.
		k13.SignUntil(2, time.Now())
		looks++
		k13.Next(func() {
			k13.Sign()
			looks++
		})
	})
	if missing, err := chain.Missing(t.Context(), entries); err != nil || len(missing) > 0 {
		t.Errorf("missing are %v, %v", missing, err)
	}
	if looks != 3 {
		t.Errorf("the chain was looked at %d times", looks)
	}
}

func TestWithoutACheckpointInTimeNobodyKnows(t *testing.T) {
	chain, k13 := start(t, "test", proofs.Patience{Pause: time.Millisecond, Most: 50 * time.Millisecond})
	entries := k13.Add(1)
	if missing, err := chain.Missing(t.Context(), entries); code(err) != "unavailable.deadline" {
		t.Errorf("missing are %v, %v", missing, err)
	}
	ctx, end := context.WithCancel(t.Context())
	k13.Next(end)
	if missing, err := chain.Missing(ctx, entries); err == nil {
		t.Errorf("missing are %v", missing)
	}
}

func TestAnErrorOfK13IsNoGap(t *testing.T) {
	chain, k13 := start(t, "test", hurry)
	entries := k13.Add(3)
	k13.Sign()
	for operation, reason := range map[string]string{
		"inclusionProof": "internal.unexpected", "latestCheckpoint": "unavailable.provider",
	} {
		k13.Fail(operation, reason)
		if missing, err := chain.Missing(t.Context(), entries); code(err) != "unavailable.provider" {
			t.Errorf("%s: missing are %v, %v", operation, missing, err)
		}
		k13.Fail(operation, "")
	}
}

func TestOnlyWhatTheSignaturesCoverCounts(t *testing.T) {
	chain, k13 := start(t, "another", hurry)
	entries := k13.Add(3)
	k13.Sign()
	if missing, err := chain.Missing(t.Context(), entries); code(err) != "internal.bad_response" {
		t.Errorf("missing are %v, %v", missing, err)
	}
}
