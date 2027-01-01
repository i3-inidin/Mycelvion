// Tests of two preparations at the same time.

package databases_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
)

func TestOnlyOnePreparationWorksAtATime(t *testing.T) {
	const workload = "k05-sixteenth"
	first, second, directory := server(t), server(t), t.TempDir()
	if _, err := first.Exec(t.Context(),
		"SELECT pg_advisory_lock(hashtextextended('preparation of the databases', 0))"); err != nil {
		t.Fatal(err)
	}
	items, err := databases.Prepare(t.Context(), second, []string{workload}, directory)
	if !errors.Is(err, databases.ErrAtWork) || len(items) != 0 {
		t.Errorf("while another one works it has made %v, %v", items, err)
	}
	if left, err := os.ReadDir(directory); err != nil || len(left) != 0 {
		t.Errorf("while another one works it has written %v, %v", left, err)
	}
	if _, err := first.Exec(t.Context(),
		"SELECT pg_advisory_unlock(hashtextextended('preparation of the databases', 0))"); err != nil {
		t.Fatal(err)
	}
	if said := prepare(t, second, workload, directory); strings.Count(said, ": made") != 2 {
		t.Errorf("after the other one:\n%s", said)
	}
	// The second connection is still open, so the lock must have ended before it.
	if said := prepare(t, first, workload, directory); strings.Count(said, ": right") != 2 {
		t.Errorf("after the second one:\n%s", said)
	}
}
