// Package treetest gives tests a volume for the log.
package treetest

import (
	"os"
	"testing"
	"time"
)

// Volume returns an empty directory that goes with the test. Tessera gives no sign when it has ended its
// work, so the directory is removed as soon as nobody writes to it any more.
func Volume(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp("", "k13-log-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 50 {
			if err = os.RemoveAll(directory); err == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("the volume stays: %v", err)
	})
	return directory
}
