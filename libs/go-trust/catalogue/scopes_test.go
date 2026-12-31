// Tests of what the scope of a delegation can be about.

package catalogue_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

func TestAScopeFollowsAPattern(t *testing.T) {
	follower := follow(t, trusttest.New(t))
	if err := follower.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := follower.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	for resource, types := range map[string][]string{
		"knowledge": {"Document", "KnowledgeSpace"}, "space/contracts": {"Document", "KnowledgeSpace"},
		"model": {"Model"}, "personal/self": {"PersonalStore"},
		"target/crm": {"Target"}, "calendar/self": {"Target"},
	} {
		if covered, known := current.Covered(resource); !known || !slices.Equal(covered, types) {
			t.Errorf("%s covers %q, %t", resource, covered, known)
		}
	}
	for _, resource := range []string{"", "space", "space/", "knowledge/contracts", "mailbox/somebody", "everything"} {
		if covered, known := current.Covered(resource); known {
			t.Errorf("%q follows no pattern and covers %q", resource, covered)
		}
	}
}
