// What the stand says about the values that it has measured.

package checks

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"
)

// steadily returns a round in which every call took the same time.
func steadily(took time.Duration, perSecond float64) reading {
	all := make([]time.Duration, 100)
	for index := range all {
		all[index] = took
	}
	return reading{all, all, perSecond}
}

// three has rounds of which the last one is in the middle.
func three() measurement {
	return measurement{
		task: task{
			contract: "k03.decision.v1", operation: "decide",
			share: 0.99, target: 15 * time.Millisecond, source: "K03 LLD 8",
		},
		readings: []reading{
			steadily(20*time.Millisecond, 300), steadily(8*time.Millisecond, 500),
			steadily(12340*time.Microsecond, 400),
		},
	}
}

func TestTheRoundInTheMiddleCounts(t *testing.T) {
	var table strings.Builder
	three().row(&table)
	want := "| k03.decision.v1/decide | 12.3 (8.0 to 20.0) | 12.3 (8.0 to 20.0) | 12.3 (8.0 to 20.0) " +
		"| 99 of 100 within 15 ms (K03 LLD 8): met | 400 (300 to 500) | 12.3 (8.0 to 20.0) |\n"
	if table.String() != want {
		t.Errorf("got  %swant %s", table.String(), want)
	}
	slow := three()
	slow.target = 10 * time.Millisecond
	table.Reset()
	slow.row(&table)
	if !strings.Contains(table.String(), "missed") {
		t.Errorf("a target of 10 ms is missed, but: %s", table.String())
	}
}

func TestNobodyTakesTheValuesForMoreThanTheyAre(t *testing.T) {
	text, err := report(machine{ci: true, run: "7", commit: "abc", cores: 4}, []measurement{three()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, notReference) {
		t.Errorf("the report does not begin with what it is not: %s", text)
	}
	_, form, _ := strings.Cut(text, "```json\n")
	form, _, _ = strings.Cut(form, "```")
	if !strings.Contains(form, `"reference_hardware": false`) {
		t.Errorf("the baseline does not say whose values it has: %s", form)
	}
	var kept baseline
	if err := json.Unmarshal([]byte(form), &kept, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	want := value{
		P50: 12.3, P95: 12.3, P99: 12.3, PerSecond: 400,
		Spread: spread{P95: [2]float64{8, 20}, PerSecond: [2]float64{300, 500}},
	}
	if got := kept.Values["k03.decision.v1/decide"]; got != want {
		t.Errorf("got %+v, not %+v", got, want)
	}
	if kept.Environment.Name != "ci-runner" || kept.Taken.Commit != "abc" {
		t.Errorf("the baseline does not say where it is from: %+v", kept)
	}
}

func TestWhatAMachineSaysAboutItself(t *testing.T) {
	file := []byte("processor\t: 0\nmodel name\t: A Processor: 2 GHz\nprocessor\t: 1\nmodel name\t: Another\n")
	if got := fact(file, "model name"); got != "A Processor: 2 GHz" {
		t.Errorf("the processor is %q", got)
	}
	if got := fact(nil, "MemTotal"); got != unsaid {
		t.Errorf("without a file the memory is %q", got)
	}
}
