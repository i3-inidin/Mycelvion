package guardians

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// token is the action token in these tests.
const token wire.ID = "0194b0a0-0000-7000-8000-000000000001"

// executions keeps what it is told, or fails.
type executions struct {
	said []execution.Block
	fail error
}

func (e *executions) Blocked(_ context.Context, said execution.Block) error {
	e.said = append(e.said, said)
	return e.fail
}

// event returns the event about a mail that a guardian has stopped, with some of its data changed.
func event(t *testing.T, changes map[string]any) events.Event {
	t.Helper()
	data := map[string]any{"guardian": "k20-smtp", "reason": "limit", "token": token, "nothing_sent": true}
	maps.Copy(data, changes)
	maps.DeleteFunc(data, func(_ string, value any) bool { return value == nil })
	text, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return events.Event{ID: wire.NewID(), Type: "k20.blocked", Data: text}
}

func TestOnlyAProofIsKept(t *testing.T) {
	proof := []execution.Block{{Token: token, Guardian: "k20-smtp", Reason: "limit"}}
	for name, each := range map[string]struct {
		changes map[string]any
		wanted  []execution.Block
		logs    string
	}{
		"a proof":                     {nil, proof, ""},
		"sent before":                 {map[string]any{"nothing_sent": false}, nil, ""},
		"it does not know":            {map[string]any{"nothing_sent": nil}, nil, ""},
		"no action token":             {map[string]any{"token": nil}, nil, ""},
		"a reason nobody knows":       {map[string]any{"reason": "tomorrow"}, nil, "ERROR"},
		"a code message without rule": {map[string]any{"reason": "template_mismatch"}, nil, "ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			kept, log := &executions{}, &strings.Builder{}
			err := take(t.Context(), event(t, each.changes), kept, slog.New(slog.NewTextHandler(log, nil)))
			if err != nil || !slices.Equal(kept.said, each.wanted) {
				t.Errorf("%v, kept %+v", err, kept.said)
			}
			if (log.Len() > 0) != (each.logs != "") || !strings.Contains(log.String(), each.logs) {
				t.Errorf("logged %q", log)
			}
		})
	}
}

// A reason that K20 has and the entry about an execution has not would lose the proof. A new one has to be
// added there, or here to those that are about no action.
func TestTheEntryAboutAnExecutionKnowsTheReasonsOfK20(t *testing.T) {
	var theirs struct {
		Schemas struct {
			Definitions struct {
				Reason struct {
					Values []string `json:"enum"`
				} `json:"k20-guardian.Reason"`
			} `json:"$defs"`
		} `json:"schemas"`
	}
	if err := json.Unmarshal(eventsText, &theirs); err != nil {
		t.Fatal(err)
	}
	entry, declared := evidence.Types.Schema("type.h.execution")
	reasons := theirs.Schemas.Definitions.Reason.Values
	if len(reasons) == 0 || !declared {
		t.Fatal("the contracts have changed their form")
	}
	for _, reason := range reasons {
		if about := reason != "template_mismatch"; isAboutActions(reason) != about {
			t.Errorf("%s: about actions %t", reason, about)
		}
	}
	if ours := entry.Properties["block_reason"].Enum.Values; len(ours) != len(reasons)-1 {
		t.Errorf("%v\nand\n%v", ours, reasons)
	}
}

// An event comes again as long as that can help, and the later ones wait for it.
func TestOnlyWhatARepeatCanChangeComesAgain(t *testing.T) {
	down := errors.New("the database does not answer")
	for failure, level := range map[error]string{
		declaration.ErrUnknown: "WARN", execution.ErrContradiction: "ERROR", execution.ErrFollowed: "INFO", down: "",
	} {
		log := &strings.Builder{}
		kept := &executions{fail: fmt.Errorf("told: %w", failure)}
		err := take(t.Context(), event(t, nil), kept, slog.New(slog.NewTextHandler(log, nil)))
		if again := level == ""; errors.Is(err, down) != again || (err != nil) != again {
			t.Errorf("%v: %v", failure, err)
		}
		if (log.Len() > 0) != (level != "") || !strings.Contains(log.String(), level) {
			t.Errorf("%v: logged %q", failure, log)
		}
	}
}

func TestOtherEventsOfK20AreLeftAlone(t *testing.T) {
	kept, other := &executions{}, event(t, nil)
	other.Type = "k20.probe.failed"
	if err := take(t.Context(), other, kept, slog.New(slog.DiscardHandler)); err != nil || kept.said != nil {
		t.Errorf("%v, kept %+v", err, kept.said)
	}
}
