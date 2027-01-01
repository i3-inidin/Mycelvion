package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts, whether an operation is built or not.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{Component: component()})
}
