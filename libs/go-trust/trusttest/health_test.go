// Tests of what the stand-ins say about themselves.

package trusttest_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

func TestStandInsSayWhetherTheyWork(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	chain := kernel.Client("k14", evidence.Provider(kernel.Chain.Address), nil)
	vault := kernel.Client("k14", keys.Provider(kernel.Vault.Address), nil)
	expect := func(state string) {
		t.Helper()
		var said struct {
			Acceptor string `json:"acceptor"`
			State    string `json:"state"`
		}
		for _, asked := range []*client.Client{chain, vault} {
			if _, err := asked.Call(ctx, "health", client.Input{}, &said); err != nil {
				t.Fatal(err)
			}
		}
		if said.Acceptor != state || said.State != state {
			t.Errorf("the chain says %s and the vault %s, expected %s", said.Acceptor, said.State, state)
		}
	}
	expect("ready")
	kernel.Chain.Fail("halted.provider")
	kernel.Vault.Fail("halted.provider")
	expect("halted")
	kernel.Chain.Fail("")
	kernel.Vault.Fail("")
	expect("ready")
}
