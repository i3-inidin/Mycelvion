// What the stand says about the speed of the platform: a table for people, and the same values in the form
// of a baseline, which counts when somebody has put it into the repository (ADR-0032, E0-9).

package checks

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

// notReference is the first line of every report. The hardware for which the design has its targets is not
// chosen yet, so nothing that the stand runs on is that.
const notReference = "**Not reference hardware; does not meet E0-9 (ADR-0032).**"

// baseline is the form in which measured values are kept.
type baseline struct {
	Environment environment      `json:"environment"`
	Taken       origin           `json:"taken"`
	Values      map[string]value `json:"values"`
}

// environment is the machine of the values.
type environment struct {
	Name string `json:"name"`
	// ReferenceHardware is always there, so that nobody takes the values for more than they are.
	ReferenceHardware bool   `json:"reference_hardware"`
	Note              string `json:"note"`
	// Resembles is the profile of an installation that is nearest: one instance of everything.
	Resembles string `json:"resembles"`
}

// origin says where the values come from.
type origin struct {
	Runs   []string `json:"runs"`
	Commit string   `json:"commit"`
	On     string   `json:"on"`
}

// value has the times of an operation in milliseconds, and how many answers there were in a second.
type value struct {
	P50       float64 `json:"p50_ms"`
	P95       float64 `json:"p95_ms"`
	P99       float64 `json:"p99_ms"`
	PerSecond float64 `json:"per_second"`
	Spread    spread  `json:"spread"`
}

// spread has the lowest and the highest value of what a later run is compared with.
type spread struct {
	P95       [2]float64 `json:"p95_ms"`
	PerSecond [2]float64 `json:"per_second"`
}

// machine is where the stand runs.
type machine struct {
	ci                bool
	processor, memory string
	image             string
	run, commit       string
	cores, containers int
}

// machineOf looks at the machine. What it does not say is unknown, such as all of a file that it does not have.
func machineOf(ctx context.Context, stand *containers.Stand) (machine, error) {
	count, err := stand.Running(ctx)
	if err != nil {
		return machine{}, err
	}
	processor, _ := os.ReadFile("/proc/cpuinfo")
	memory, _ := os.ReadFile("/proc/meminfo")
	return machine{
		ci:        os.Getenv("GITHUB_ACTIONS") == "true",
		processor: fact(processor, "model name"), memory: fact(memory, "MemTotal"),
		image: cmp.Or(strings.TrimSpace(os.Getenv("ImageOS")+" "+os.Getenv("ImageVersion")), unsaid),
		run:   cmp.Or(os.Getenv("GITHUB_RUN_ID"), unsaid), commit: cmp.Or(os.Getenv("GITHUB_SHA"), unsaid),
		cores: runtime.NumCPU(), containers: count,
	}, nil
}

// unsaid stands for what the machine does not say about itself.
const unsaid = "unknown"

// fact returns the first value with a name in a file of the kernel that has lines such as "MemTotal: 5 kB".
func fact(file []byte, name string) string {
	lines := bufio.NewScanner(bytes.NewReader(file))
	for lines.Scan() {
		key, value, _ := strings.Cut(lines.Text(), ":")
		if strings.TrimSpace(key) == name {
			return cmp.Or(strings.TrimSpace(value), unsaid)
		}
	}
	return unsaid
}

// environment describes the machine for a baseline.
func (m machine) environment() environment {
	name := "ci-runner"
	if !m.ci {
		name = unsaid
	}
	return environment{
		Name: name, Resembles: "small",
		Note: fmt.Sprintf("%s, %d cores, %s of memory; %d containers and the load on one machine",
			m.processor, m.cores, m.memory, m.containers),
	}
}

// report returns the table with the circumstances, and the values in the form of a baseline.
func report(where machine, found []measurement) (string, error) {
	kept := baseline{
		Environment: where.environment(), Values: map[string]value{},
		Taken: origin{Runs: []string{where.run}, Commit: where.commit, On: time.Now().UTC().Format(time.DateOnly)},
	}
	var text strings.Builder
	fmt.Fprintf(&text, "%s\n\nMeasured on: %s. Image of the runner: %s. Commit: %s.\n\n"+
		"The first times are those at %d calls a second, counted from the moment a call was due; the last two "+
		"columns are about %d callers at the same time. A value is that of the middle round of %d, then the "+
		"lowest and the highest one. All times are in ms.\n\n"+
		"| Operation | Half | 95 of 100 | 99 of 100 | Target | Answers a second | 95 of 100 then |\n"+
		"|---|---|---|---|---|---|---|\n",
		notReference, kept.Environment.Note, where.image, where.commit, time.Second/pace, crowd, attempts)
	for _, each := range found {
		each.row(&text)
		kept.Values[each.String()] = each.value()
	}
	form, err := json.Marshal(kept, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("write the values: %w", err)
	}
	fmt.Fprintf(&text, "\nThe same as a baseline:\n\n```json\n%s\n```\n", form)
	return text.String(), nil
}

// millis returns a time in milliseconds, rounded to a tenth.
func millis(duration time.Duration) float64 {
	return math.Round(float64(duration)/float64(time.Millisecond)*10) / 10
}

// measurement is what all rounds say about an operation.
type measurement struct {
	task
	readings []reading
}

// middle returns the round of which as many others are faster as slower, by the 95th percentile.
func (m measurement) middle() reading {
	sorted := slices.SortedFunc(slices.Values(m.readings), func(a, b reading) int {
		return cmp.Compare(percentile(a.paced, 0.95), percentile(b.paced, 0.95))
	})
	return sorted[len(sorted)/2]
}

// spread returns the lowest and the highest value of all rounds.
func (m measurement) spread(value func(reading) float64) [2]float64 {
	values := make([]float64, len(m.readings))
	for index, each := range m.readings {
		values[index] = value(each)
	}
	return [2]float64{slices.Min(values), slices.Max(values)}
}

// row writes the operation as a line of the table. Beside a value of the round in the middle are the lowest
// and the highest one of all rounds.
func (m measurement) row(table *strings.Builder) {
	middle := m.middle()
	cell := func(form string, value func(reading) float64) string {
		all := m.spread(value)
		return fmt.Sprintf(form+" ("+form+" to "+form+")", value(middle), all[0], all[1])
	}
	paced := func(share float64) string {
		return cell("%.1f", func(of reading) float64 { return millis(percentile(of.paced, share)) })
	}
	kept := "missed"
	if percentile(middle.paced, m.share) <= m.target {
		kept = "met"
	}
	fmt.Fprintf(table, "| %s | %s | %s | %s | %.0f of 100 within %.0f ms (%s): %s | %s | %s |\n", m.task,
		paced(0.5), paced(0.95), paced(0.99), m.share*100, millis(m.target), m.source, kept,
		cell("%.0f", func(of reading) float64 { return of.perSecond }),
		cell("%.1f", func(of reading) float64 { return millis(percentile(of.full, 0.95)) }))
}

// value returns the measurement as a part of a baseline.
func (m measurement) value() value {
	middle := m.middle()
	return value{
		P50: millis(percentile(middle.paced, 0.5)), P95: millis(percentile(middle.paced, 0.95)),
		P99: millis(percentile(middle.paced, 0.99)), PerSecond: math.Round(middle.perSecond),
		Spread: spread{
			P95:       m.spread(func(of reading) float64 { return millis(percentile(of.paced, 0.95)) }),
			PerSecond: m.spread(func(of reading) float64 { return math.Round(of.perSecond) }),
		},
	}
}
