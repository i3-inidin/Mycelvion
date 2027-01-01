package api

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

func TestWhatNobodyCouldCheckIsNeitherRightNorDifferent(t *testing.T) {
	text := Preparation(Occasion{Title: "Preparation"}, []installation.Item{
		{Name: "login a", State: installation.Made}, {Name: "login b", State: installation.Right},
		{Name: "rights", State: installation.Unknown}, {Name: "nothing said"},
	})
	for _, part := range []string{
		"made       login a\n", "right      login b\n", "unknown    rights\n", "unknown    nothing said\n",
		"\nMade: 1. Right: 1. Different: 0. Unknown: 2.\n" +
			"What is unknown could not be checked. The error names the cause.\n",
	} {
		if !strings.Contains(text, part) {
			t.Errorf("there is no %q in\n%s", part, text)
		}
	}
	if strings.Contains(text, "left as it is") {
		t.Errorf("something is different in\n%s", text)
	}
}
