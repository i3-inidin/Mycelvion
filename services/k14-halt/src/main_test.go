package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// nobody is an address at which nothing listens. The unit does its work without the event transport.
const nobody = "127.0.0.1:1"

// settings returns those of a single node besides the ones that every unit has.
func settings(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{"DATA_DIR": t.TempDir(), "RAFT_LISTEN": "127.0.0.1:0", "EVENTS_ADDRESS": nobody}
}

// The unit keeps its contract, whether an operation is built or not. A single node is enough here.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings:  settings(t),
		NoHalts:   true,
	})
}
