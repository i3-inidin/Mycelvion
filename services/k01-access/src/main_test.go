package main

import (
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// TestMain gives the unit a web application, as the image has it.
func TestMain(m *testing.M) { os.Exit(withApplication(func() int { return storetest.Main(m) })) }

// The unit keeps the contracts of its inner door. Those of the outer one are not for components; the tests
// with a browser have them.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Neighbours: func(kernel *trusttest.Kernel) map[string]string {
			return (&entrance{t: t, kernel: kernel}).surroundings()
		},
	})
}
