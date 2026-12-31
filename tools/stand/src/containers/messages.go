// The messages of the containers that tell why a check has failed: what belongs to the calls that went wrong,
// and what somebody calls an error at the same time.

package containers

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// shownCalls, shownLines and shownErrors bound what a failed check prints. Where one thing is broken,
	// hundreds of calls fail in the same way.
	shownCalls  = 10
	shownLines  = 20
	shownErrors = 40
	// shownText is how much of one message is printed.
	shownText = 1000
	// margin is how long before and after a call an error may have to do with it.
	margin = time.Second
)

var (
	// severe is what a unit and severeText what a program that is not ours writes with an error.
	severe     = regexp.MustCompile(`(?i)"level": ?"(error|fatal|panic)"`)
	severeText = regexp.MustCompile(`\b(ERROR|FATAL|PANIC):|\[(ERR|FTL)\]|(?i)level=(error|fatal|panic)\b`)
)

// Call is a call of a check, with what its lines in the logs have in common.
type Call struct {
	Name, Run, Trace string
	Began, Ended     time.Time
}

// message is a line of a container.
type message struct {
	container string
	at        time.Time
	text      string
}

// Explain prints what the containers say about the calls that went wrong. Without such a call it prints the
// last errors since the check began.
func (s *Stand) Explain(ctx context.Context, began time.Time, failed []Call) error {
	if len(failed) > 0 {
		began = slices.MinFunc(failed, func(a, b Call) int { return a.Began.Compare(b.Began) }).Began
	}
	said, err := ask(ctx, "compose", "--file", s.path("compose.json"), "logs", "--no-color", "--timestamps",
		"--since", began.Add(-margin).UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	fmt.Print(explanation(failed, messages(said)))
	return nil
}

// messages reads the lines of all containers and puts them into the order of their time. It leaves out what is
// no message of a container.
func messages(said string) []message {
	var found []message
	for line := range strings.Lines(said) {
		container, rest, _ := strings.Cut(line, "|")
		stamp, text, _ := strings.Cut(strings.TrimSpace(rest), " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err == nil {
			found = append(found, message{strings.TrimSpace(container), at, text})
		}
	}
	slices.SortStableFunc(found, func(a, b message) int { return a.at.Compare(b.at) })
	return found
}

// isError reports whether a container calls its message an error.
func (m message) isError() bool {
	if strings.HasPrefix(m.text, "{") {
		return severe.MatchString(m.text)
	}
	return severeText.MatchString(m.text)
}

// belongs reports whether a message names the run or the trace of a call.
func (m message) belongs(to Call) bool {
	return to.Run != "" && strings.Contains(m.text, to.Run) || to.Trace != "" && strings.Contains(m.text, to.Trace)
}

// near reports whether a message was written during a call, or shortly before or after it.
func (m message) near(call Call) bool {
	return !m.at.Before(call.Began.Add(-margin)) && !m.at.After(call.Ended.Add(margin))
}

// explanation returns the messages of the first calls, and the errors of all containers at the time of any.
func explanation(failed []Call, all []message) string {
	var text strings.Builder
	for _, call := range failed[:min(len(failed), shownCalls)] {
		fmt.Fprintf(&text, "\n%s, %s, run %s, trace %s:\n",
			call.Name, call.Began.UTC().Format(time.RFC3339Nano), call.Run, call.Trace)
		own := slices.DeleteFunc(slices.Clone(all), func(each message) bool { return !each.belongs(call) })
		list(&text, own[:min(len(own), shownLines)], len(own))
	}
	if left := len(failed) - shownCalls; left > 0 {
		fmt.Fprintf(&text, "\nand %d more calls that went wrong\n", left)
	}
	errors := slices.DeleteFunc(slices.Clone(all), func(each message) bool {
		return !each.isError() || len(failed) > 0 && !slices.ContainsFunc(failed, each.near)
	})
	fmt.Fprint(&text, "\nErrors of all containers at that time:\n")
	list(&text, errors[max(0, len(errors)-shownErrors):], len(errors))
	return text.String()
}

// list writes messages, and how many of all there are if these are not all.
func list(text *strings.Builder, shown []message, all int) {
	for _, each := range shown {
		said := each.text
		if len(said) > shownText {
			said = strings.ToValidUTF8(said[:shownText], "") + " …"
		}
		fmt.Fprintf(text, "  %s %s | %s\n", each.at.UTC().Format("15:04:05.000"), each.container,
			strings.TrimSpace(said))
	}
	switch {
	case all == 0:
		fmt.Fprint(text, "  none\n")
	case all > len(shown):
		fmt.Fprintf(text, "  %d of %d messages\n", len(shown), all)
	}
}
