// Which messages of the containers a failed check shows.

package containers

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// said is what Docker Compose shows of four containers.
const said = `k16-1          | 2026-12-31T17:10:44.173000000Z {"level":"WARN","msg":"answered","run":"r1","trace":"t1"}
k02-1          | 2026-12-31T17:10:44.101000000Z {"level":"ERROR","msg":"no evidence","run":"r1"}
k18-database-1 | 2026-12-31T17:10:44.042000000Z 2026-12-31 17:10:44.042 UTC [305] FATAL:  no connection left
k18-database-1 | 2026-12-31T17:10:30.000000000Z 2026-12-31 17:10:30.000 UTC [300] ERROR:  long before
k03-1          | 2026-12-31T17:10:44.050000000Z {"level":"INFO","msg":"nothing FATAL: here","trace":"t2"}
k18-nats-1     | 2026-12-31T17:10:44.900000000Z [1] 2026/12/31 17:10:44.900 [ERR] a connection has ended
 Container k18-nats-1  Running
`

// callAt returns a call that took some milliseconds.
func callAt(t *testing.T, began string, run, trace string) Call {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, began)
	if err != nil {
		t.Fatal(err)
	}
	return Call{Name: "k16-budget, halted", Run: run, Trace: trace, Began: at, Ended: at.Add(161 * time.Millisecond)}
}

// inOrder checks that a text has these parts, one after the other.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	rest := text
	for _, part := range parts {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("%q is not there, or too early:\n%s", part, text)
		}
		rest = after
	}
}

func TestAFailedCallShowsWhatTheContainersSayAboutIt(t *testing.T) {
	text := explanation([]Call{callAt(t, "2026-12-31T17:10:44.012Z", "r1", "t1")}, messages(said))
	inOrder(t, text, "run r1, trace t1", "17:10:44.101 k02-1 | {", "17:10:44.173 k16-1 | {",
		"Errors of all containers", "k18-database-1 | 2026-12-31 17:10:44.042 UTC [305] FATAL", "k02-1", "[ERR]")
	for _, other := range []string{"long before", "k03-1", "Running"} {
		if strings.Contains(text, other) {
			t.Errorf("%q has nothing to do with it:\n%s", other, text)
		}
	}
}

func TestWithoutACallTheErrorsAreShown(t *testing.T) {
	inOrder(t, explanation(nil, messages(said)), "Errors", "long before", "FATAL", "k02-1", "[ERR]")
	inOrder(t, explanation(nil, nil), "Errors", "none")
}

func TestManyFailedCallsStayReadable(t *testing.T) {
	var calls []Call
	var lines strings.Builder
	for number := range 400 {
		run := fmt.Sprintf("run-%03d", number)
		calls = append(calls, callAt(t, "2026-12-31T17:10:44.012Z", run, "t"+run))
		fmt.Fprintf(&lines, "k02-1 | 2026-12-31T17:10:44.1Z {\"level\":\"ERROR\",\"run\":%q,\"error\":%q}\n",
			run, strings.Repeat("ü", 2*shownText))
	}
	text := explanation(calls, messages(lines.String()))
	inOrder(t, text, "run run-009", "and 390 more calls", "40 of 400 messages")
	if limit := (shownCalls + shownErrors + 1) * (shownText + 200); len(text) > limit {
		t.Errorf("%d bytes for 400 calls", len(text))
	}
}
