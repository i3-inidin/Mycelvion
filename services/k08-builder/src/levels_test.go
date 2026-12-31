// Test of what K15 gets to know about test runs (K08 LLD 4, step 7).

package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// levelOf finds the levels in the reports of the unit that have these values: a kind, and an outcome if there is one.
func levelOf(values ...string) *regexp.Regexp {
	names := []string{"kind", "outcome"}
	attributes := make([]string, len(values))
	for index, value := range values {
		attributes[index] = `\{"key":"` + names[index] + `","value":\{"stringValue":"` + value + `"\}\}`
	}
	return regexp.MustCompile(
		`\[` + strings.Join(attributes, ",") + `\],"timeUnixNano":"[0-9]+","asDouble":([0-9.]+)`)
}

func TestWhatK15SeesOfTestRuns(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	sees := func(what, level string, values ...string) {
		t.Helper()
		pattern := levelOf(values...)
		stage.wait(what, func() bool {
			found := pattern.FindAllStringSubmatch(stage.Collector.Reported("k08"), -1)
			return len(found) > 0 && found[len(found)-1][1] == level
		})
	}
	sees("that nothing waits for a person", "0", "review")
	run := stage.undecided()
	sees("a run that waits for a decision", "1", "review")
	sees("no agent without cases", "0", "cases")
	stage.blocked(stage.registry(), stage.begun(nil).Entry, wire.NewID())
	sees("a blocked agent without cases", "1", "cases")
	stage.must(deciding(deputy, run.ID, "polite", "passed"), nil)
	sees("that nothing waits for a decision any more", "0", "review")
	sees("a run that has passed", "1", "author", "passed")
	if strings.Contains(stage.Collector.Reported("k08"), string(deputy)) {
		t.Error("K15 gets to know who has decided")
	}
}
