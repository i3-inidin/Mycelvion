package checks

import "testing"

func TestALossCoversOnlyWhatIsGone(t *testing.T) {
	loss := journalLoss{Instance: "k18-a", Last: 4, Known: 9}
	for name, test := range map[string]struct {
		used journalEntry
		want bool
	}{
		"the last one that is there":     {journalEntry{Instance: "k18-a", Sequence: 4}, false},
		"the first one that is gone":     {journalEntry{Instance: "k18-a", Sequence: 5}, true},
		"the last one of a section":      {journalEntry{Instance: "k18-a", Sequence: 9}, true},
		"one that the chain never knew":  {journalEntry{Instance: "k18-a", Sequence: 10}, false},
		"the same place of another life": {journalEntry{Instance: "k18-b", Sequence: 5}, false},
	} {
		if loss.covers(test.used) != test.want {
			t.Errorf("%s: covered is %t", name, !test.want)
		}
	}
}
