package protection_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/protection"
)

func TestTheClassThatNeedsTheMostProtectionCounts(t *testing.T) {
	current, err := catalogue.Read([]byte(`{"version": "1", "data_classes": [
		{"id": "open", "rank": 0}, {"id": "house", "rank": 1}, {"id": "locked", "rank": 2}
	], "label_mapping": {"default_without_label": "house"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range []struct {
		ids     []string
		highest string
	}{
		{[]string{"open"}, "open"}, {[]string{"open", "locked", "house"}, "locked"},
		{[]string{"locked", "gone"}, ""}, {nil, ""},
	} {
		class, err := protection.Highest(current, each.ids...)
		if class.ID != each.highest || (err != nil) != (each.highest == "") {
			t.Errorf("%q gives %q, %v", each.ids, class.ID, err)
		}
	}
}
