package preferences_test

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
)

func TestAnAnswerFollowsAsManyPreferencesAsItCan(t *testing.T) {
	short := make([]preferences.Preference, 21)
	long := []preferences.Preference{
		{Text: strings.Repeat("ä", 3000)}, {Text: strings.Repeat("ä", 1000)}, {Text: "Briefly."},
	}
	for name, each := range map[string]struct {
		all  []preferences.Preference
		want int
	}{
		"none": {nil, 0}, "few": {short[:20], 20}, "many": {short, 20}, "at most": {long[:2], 2}, "long": {long, 2},
	} {
		if found := preferences.Fitting(each.all); len(found) != each.want {
			t.Errorf("%s: %d preferences, not %d", name, len(found), each.want)
		}
	}
}
