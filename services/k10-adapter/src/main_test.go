package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts, whether an operation is built or not. Neither the event transport nor the
// keeper of the credentials is there, which must not stop the unit.
func TestContracts(t *testing.T) {
	const nobody = "127.0.0.1:1"
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings: map[string]string{
			"EVENTS_ADDRESS": nobody, "K18_SECRETS_ADDRESS": "https://" + nobody,
			"CONFIGURATION_FILE": file(t, []byte("{}")),
		},
	})
}
