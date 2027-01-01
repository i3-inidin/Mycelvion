package checks

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAnEpochSaysWhatIsLost(t *testing.T) {
	last, stamped := checkpoint{Epoch: 1, Size: 90}, checkpoint{Epoch: 1, Size: 80}
	right := beginning{Epoch: 2, From: 50, To: 95, Witnessed: 80, Restored: 50, Reason: cause}
	if err := right.fits(last, stamped, 52); err != nil {
		t.Error(err)
	}
	for wrong, change := range map[string]func(b *beginning){
		"its number":                            func(b *beginning) { b.Epoch = 3 },
		"the first lost entry":                  func(b *beginning) { b.From = 51 },
		"the last lost entry":                   func(b *beginning) { b.To = 88 },
		"the last checkpoint with a time stamp": func(b *beginning) { b.Witnessed = 70 },
		"the reason":                            func(b *beginning) { b.Reason = "storage_loss" },
	} {
		other := right
		change(&other)
		if err := other.fits(last, stamped, 52); !strings.HasSuffix(errorText(err), ": "+wrong) {
			t.Errorf("%s: %v", wrong, err)
		}
	}
	if err := right.fits(last, stamped, 49); err == nil {
		t.Error("more entries came back than the backup has")
	}
}

func TestNobodyGetsAnAnswerBeforeTheRelease(t *testing.T) {
	release := time.Now()
	r := &restoring{releasing: release}
	of := &series{outcomes: []outcome{
		{began: release.Add(-time.Second), err: errors.New("halted")}, {began: release.Add(time.Second)},
	}}
	if err := r.silent(of); err != nil {
		t.Error(err)
	}
	of.outcomes = append(of.outcomes, outcome{began: release.Add(-time.Minute)})
	if err := r.silent(of); err == nil {
		t.Error("an answer before the release is right")
	}
}
