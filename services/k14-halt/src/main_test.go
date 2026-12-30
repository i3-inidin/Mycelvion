package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contract, whether an operation is built or not. A single node is enough here.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings:  map[string]string{"DATA_DIR": t.TempDir(), "RAFT_LISTEN": "127.0.0.1:0"},
		NoHalts:   true,
	})
}
