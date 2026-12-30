// Measures what the check costs the components when the registry is full (K04 LLD 1).

package main

import (
	"slices"
	"testing"
	"time"
)

const (
	// target is that of the design for 99 of 100 checks.
	target = 5 * time.Millisecond
	// checks is the size of a sample.
	checks = 500
)

// fill registers twenty thousand models that are admitted.
var fill = []string{
	`INSERT INTO entry SELECT 'filler-' || n, 'model', 'filler-' || n, 'A model', 'works', '-', '-',
  'answer-question', 'limited', '', 'active', now() FROM generate_series(1, 20000) n`,
	`INSERT INTO version SELECT 'filler-' || n, 1, 0, 0, '{}', '-', '', 'human', '', now(), '-'
FROM generate_series(1, 20000) n`,
	`INSERT INTO admission SELECT 'filler-' || n, 'filler-' || n, 1, 0, 0, 'works', '{}', current_date + 90,
  'admitted', '-', '-', now(), '-', now(), '', '', '', now() FROM generate_series(1, 20000) n`,
	"ANALYZE entry, admission",
}

func TestTheCheckIsFastEnoughForEveryStep(t *testing.T) {
	stage := start(t, nil)
	stage.admitted(stage.modelWith(nil, "1.0.0"), "1.0.0")
	stage.sql(fill...)
	var best time.Duration
	// The machine of the tests does other work as well, which only adds time: the best sample counts.
	for sample := range 5 {
		took := make([]time.Duration, checks)
		for index := range took {
			begun := time.Now()
			if found := stage.check("k03", nil); !found.Admitted {
				t.Fatalf("answer %+v", found)
			}
			took[index] = time.Since(begun)
		}
		slices.Sort(took)
		if slowest := took[checks*99/100]; sample == 0 || slowest < best {
			best = slowest
		}
	}
	if best > target {
		t.Errorf("99 of 100 checks take up to %s, not %s", best, target)
	}
}
