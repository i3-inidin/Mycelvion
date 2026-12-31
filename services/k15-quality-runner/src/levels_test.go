// Tests of what K15 gets to know about the pilot targets (K15 LLD 4.4).

package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/tests/standin"
)

// level is one point of a level in a report: the test set, up to two more attributes, and the number.
var level = regexp.MustCompile(`"attributes":\[\{"key":"test_set","value":\{"stringValue":"handbook"\}\}` +
	`(?:,\{"key":"kind","value":\{"stringValue":"(\w+)"\}\})?` +
	`(?:,\{"key":"question_class","value":\{"stringValue":"(\w*)"\}\})?\],"timeUnixNano":"\d+","asDouble":([\d.e+-]+)`)

// measured waits until the unit has reported a level, and returns its points in lines of text.
func (s *stage) measured(name string) map[string]string {
	s.t.Helper()
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		for _, part := range strings.Split(s.Collector.Reported("k15"), `"name":"mycelvion.`)[1:] {
			points := level.FindAllStringSubmatch(part, -1)
			if !strings.HasPrefix(part, "k15.quality."+name+`"`) || len(points) == 0 {
				continue
			}
			found := map[string]string{}
			for _, point := range points {
				found[strings.TrimSpace(point[1]+" "+point[2])] = point[3]
			}
			return found
		}
	}
	s.t.Fatalf("nobody has reported %s", name)
	return nil
}

func TestTheLastCompletedRunIsMeasured(t *testing.T) {
	s := prepare(t)
	s.assistant.Reply(func(asked standin.Asked) standin.Reply {
		// Everybody gets what only the manager may see.
		asked.Person = people["manager"]
		return s.answer(asked)
	})
	first, _ := s.complete()
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	s.keep("default", handbook)
	s.start(quiet)
	for name, want := range map[string]map[string]string{
		"share":  {"answers_with_evidence": "1", "correct_abstentions": "1", "correct_answers": "1"},
		"faults": {"rights_violations": "1", "evidence_gaps": "0"},
		"met": {
			"answers_with_evidence": "1", "correct_abstentions": "1", "correct_answers": "1",
			"rights_violations": "0", "evidence_gaps": "1", "first_claim simple": "1", "first_claim complex": "1",
			"complete simple": "1", "complete complex": "1",
		},
	} {
		if got := s.measured(name); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s is %v instead of %v", name, got, want)
		}
	}
	if times := s.measured("latency"); len(times) != 4 {
		t.Errorf("the times are %v", times)
	}
}

func TestATestSetThatNeverCompletesGetsOlder(t *testing.T) {
	s := prepare(t)
	s.keep("default", handbook)
	s.execute("UPDATE quality_run SET started = started - make_interval(days => 3)")
	s.start(quiet)
	age := s.measured("age")[""]
	var seconds float64
	if _, err := fmt.Sscan(age, &seconds); err != nil || seconds < 3*24*3600 || seconds > 3*24*3600+60 {
		t.Errorf("it is %s seconds old, %v", age, err)
	}
	if said := s.Collector.Reported("k15"); strings.Contains(said, `"stringValue":"rights_violations"`) {
		t.Error("something was measured without a completed run")
	}
}
