// Whom the check of the keys lets use a purpose, and whom it does not.

package checks

import (
	"strings"
	"testing"
)

// A purpose belongs to one component (K18 LLD 3). The check needs another one that has nothing to do with it.
func TestPurposesHaveAUserAndAStranger(t *testing.T) {
	rules, err := readRules()
	if err != nil || len(rules) == 0 {
		t.Fatalf("%d key rules: %v", len(rules), err)
	}
	used := 0
	for _, each := range rules {
		owner, _, _ := strings.Cut(each.Purpose, ".")
		if user, _, _ := strings.Cut(each.user(), "-"); user == owner {
			used++
		} else if user != "" {
			t.Errorf("%s is used by %s", each.Purpose, user)
		}
		if each.stranger() == owner {
			t.Errorf("%s has its own component as a stranger", each.Purpose)
		}
	}
	if used == 0 {
		t.Error("no component uses any key")
	}
}
