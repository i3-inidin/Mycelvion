// Tests of the command line; what the tasks do is tested together with the Rust side.

package main

import (
	"io"
	"testing"
)

func TestUnclearTasksAreRefused(t *testing.T) {
	directory := t.TempDir()
	for _, arguments := range [][]string{
		{},
		{"serve"},
		{"serve", directory, "127.0.0.1:1"},
		{"dial", directory},
		{"unknown", directory},
		{"sign", directory},
		{"verify", directory},
		{"dial", directory, "127.0.0.1:1"},
		{"serve", directory + "/missing"},
	} {
		if err := run(arguments, io.Discard); err == nil {
			t.Errorf("%v was accepted", arguments)
		}
	}
}
