// Tests of what the stand-in for K13 gives back: entries with their leaf, and proofs.

package evidence_test

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestAnEntryComesBackWithTheLeafOfItsContent(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	place, err := writer(t, kernel, "k03").Write(ctx, decision("", "allowed"))
	if err != nil {
		t.Fatal(err)
	}
	ask := func(workload, operation string, input client.Input) (map[string]any, error) {
		var answer map[string]any
		calls := kernel.Client(workload, evidence.Provider(kernel.Chain.Address), nil)
		_, err := calls.Call(ctx, operation, input, &answer)
		return answer, err
	}
	first := client.Input{Path: map[string]string{"sequence": "0"}}
	entry, err := ask("k03", "getEntry", first)
	if err != nil {
		t.Fatal(err)
	}
	named := entry["leaf"]
	for _, name := range []string{"epoch", "sequence", "leaf"} {
		delete(entry, name)
	}
	text, err := wire.Canonical(entry)
	if err != nil {
		t.Fatal(err)
	}
	if leaf := wire.SHA256(append([]byte{0}, text...)); leaf != place.Hash || named != string(leaf) {
		t.Errorf("the entry leads to %s, written as %s and given back as %v", leaf, place.Hash, named)
	}
	if other, err := ask("k09", "getEntry", first); err == nil {
		t.Errorf("k09 reads an entry of k03: %v", other)
	}
	of := client.Input{Query: url.Values{"epoch": {"1"}, "sequence": {"0"}, "size": {"1"}}}
	if proof, err := ask("k03", "inclusionProof", of); err == nil {
		t.Errorf("a proof that no test has made: %v", proof)
	}
	kernel.Chain.Prove(func(sequence, size uint64) ([]wire.Hash, error) {
		return kernel.Chain.Leaves()[sequence:size], nil
	})
	if proof, err := ask("k03", "inclusionProof", of); err != nil ||
		!reflect.DeepEqual(proof["hashes"], []any{string(place.Hash)}) {
		t.Errorf("proof %v, %v", proof, err)
	}
}
