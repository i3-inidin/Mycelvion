package conversations_test

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

func TestTitleIsTheBeginningOfTheQuestion(t *testing.T) {
	const long = "Welche Fristen gelten für die Kündigung von Verträgen mit Lieferanten außerhalb der Union, wenn"
	for _, each := range []struct{ question, title string }{
		{"  How many\n\tdays off? ", "How many days off?"},
		{long, "Welche Fristen gelten für die Kündigung von Verträgen mit Lieferanten…"},
		{strings.Repeat("ö", 80), strings.Repeat("ö", 80)},
		{strings.Repeat("ö", 200), strings.Repeat("ö", 79) + "…"},
	} {
		if title := conversations.Title(each.question); title != each.title {
			t.Errorf("the title of %q is %q", each.question, title)
		}
	}
}
