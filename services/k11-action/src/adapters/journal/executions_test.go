package journal_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// limits stands in for K16. It hears nothing as long as it is down.
type limits struct {
	mu    sync.Mutex
	down  bool
	heard []string
}

// Close implements journal.Limits.
func (l *limits) Close(ctx context.Context, reservation wire.ID, counts bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.down {
		return errors.New("k16 does not answer")
	}
	call, _ := callctx.From(ctx)
	l.heard = append(l.heard, fmt.Sprintf("%s %s %s %t", call.Purpose, call.Run, reservation, counts))
	return nil
}

// set says whether K16 is down from now on.
func (l *limits) set(down bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = down
}

// next returns what K16 hears next.
func (l *limits) next(t *testing.T) string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		l.mu.Lock()
		if len(l.heard) > 0 {
			said := l.heard[0]
			l.heard = l.heard[1:]
			l.mu.Unlock()
			return said
		}
		l.mu.Unlock()
	}
	t.Fatal("K16 hears nothing")
	return ""
}

// reference is the ID of a mail in these tests.
const reference = "<1@example.org>"

// content and receipt are the hashes of what was sent and of the statement about it.
var content, receipt = wire.SHA256([]byte("content")), wire.SHA256([]byte("receipt"))

// sent returns the execution of a mail that its tool has taken after a second and a half.
func sent() execution.Execution {
	return execution.Execution{
		ID: wire.NewID(), State: execution.Done, Guarantee: installation.Unverifiable,
		Started: noon, Ended: noon.Add(1500 * time.Millisecond), Sent: content,
		Receipt: execution.Receipt{Hash: receipt}, Reference: reference,
		Declared: declaration.Declaration{
			ID: wire.NewID(), Attempt: declaration.Attempt{Plan: wire.NewID(), Step: 3, Number: 1},
			StepToken: wire.NewID(), Run: wire.NewID(), Purpose: "office.mail", Acting: "a-01h2xcejqtf2nbrexx3vqjhp51",
			Action: "mail.send", Tool: "mail-gateway@1.4.0", Reservation: wire.NewID(),
			Token: declaration.Token{ID: wire.NewID()},
		},
	}
}

// settle stores what became of executions.
func (s *stage) settle(t *testing.T, each ...execution.Execution) {
	t.Helper()
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		for _, settled := range each {
			if err := s.Settled(t.Context(), tx, settled); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// proven returns the entries about an execution, without what is the same in all of them.
func (s *stage) proven(t *testing.T, about execution.Execution) []string {
	t.Helper()
	if err := s.Prove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if id, at := <-s.notes.settled, <-s.notes.ended; id != about.ID || at != about.Declared.Attempt {
		t.Errorf("proven are execution %s and attempt %+v", id, at)
	}
	declared := about.Declared
	names := strings.NewReplacer(
		"office.mail "+string(declared.Run)+" ", "", string(about.ID), "EXECUTION", string(declared.Token.ID), "TOKEN",
		string(declared.StepToken), "STEP-TOKEN", string(declared.Attempt.Plan), "PLAN",
		string(content), "CONTENT", string(receipt), "RECEIPT", string(wire.SHA256([]byte(reference))), "REFERENCE",
	)
	var said []string
	_, entries := s.chain.tried()
	for _, entry := range entries[len(entries)-2:] {
		said = append(said, names.Replace(entry))
	}
	return said
}

func TestAnOutcomeIsProvenToldAndCounted(t *testing.T) {
	made := start(t)
	for name, each := range map[string]struct {
		ends          func(settled *execution.Execution)
		outcome, step string
		counts        bool
	}{
		"done": {
			ends: func(*execution.Execution) {},
			outcome: `{"content_hash":"CONTENT","execution":"EXECUTION","guarantee":"unverifiable","jti":"TOKEN",` +
				`"receipt_hash":"RECEIPT","state":"done","target_ref":"REFERENCE","user_context":"own_credentials"}`,
			step:   `{"attempt":1,"duration_ms":1500,"jti":"STEP-TOKEN","plan":"PLAN","result":"done","step":3}`,
			counts: true,
		},
		"not sent": {
			ends: func(settled *execution.Execution) {
				settled.State, settled.Reason = execution.Failed, declaration.NotExecuted
				settled.Receipt, settled.Reference = execution.Receipt{}, ""
			},
			outcome: `{"content_hash":"CONTENT","execution":"EXECUTION","guarantee":"unverifiable","jti":"TOKEN",` +
				`"state":"failed"}`,
			step: `{"attempt":1,"duration_ms":1500,"jti":"STEP-TOKEN","plan":"PLAN","reason":"not_executed",` +
				`"result":"failed","step":3}`,
		},
		"stopped by its guardian": {
			ends: func(settled *execution.Execution) {
				settled.State, settled.BlockReason, settled.Reference = execution.Blocked, "limit", ""
			},
			outcome: `{"block_reason":"limit","content_hash":"CONTENT","execution":"EXECUTION",` +
				`"guarantee":"unverifiable","jti":"TOKEN","receipt_hash":"RECEIPT","state":"blocked",` +
				`"user_context":"own_credentials"}`,
			step: `{"attempt":1,"duration_ms":1500,"jti":"STEP-TOKEN","plan":"PLAN","result":"blocked","step":3}`,
		},
		"lost at a tool that does it only once": {
			ends: func(settled *execution.Execution) {
				settled.State, settled.Reason = execution.Unresolved, declaration.Timeout
				settled.Guarantee, settled.Reference = installation.Idempotent, ""
			},
			outcome: `{"content_hash":"CONTENT","execution":"EXECUTION","guarantee":"idempotent","jti":"TOKEN",` +
				`"receipt_hash":"RECEIPT","state":"unresolved","user_context":"own_credentials"}`,
			step: `{"attempt":1,"duration_ms":1500,"idempotent":true,"jti":"STEP-TOKEN","plan":"PLAN",` +
				`"reason":"timeout","result":"unresolved","step":3}`,
			counts: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			settled := sent()
			each.ends(&settled)
			made.settle(t, settled)
			wanted := []string{"h.execution " + each.outcome, "t.step " + each.step}
			if said := made.proven(t, settled); !slices.Equal(said, wanted) {
				t.Errorf("%q\ninstead of\n%q", said, wanted)
			}
			made.next(t)
			declared := settled.Declared
			heard := fmt.Sprintf("office.mail %s %s %t", declared.Run, declared.Reservation, each.counts)
			if said := made.limits.next(t); said != heard {
				t.Errorf("K16 hears %q instead of %q", said, heard)
			}
		})
	}
}

// saying is what these tests look at in the events about executions and denials.
type saying struct {
	Execution wire.ID          `json:"execution"`
	Token     wire.ID          `json:"token"`
	Agent     wire.Pseudonym   `json:"agent"`
	Tool      string           `json:"tool"`
	State     string           `json:"state"`
	Resolved  string           `json:"resolved_as"`
	By        string           `json:"resolved_by"`
	Stage     string           `json:"stage"`
	Evidence  wire.EvidenceRef `json:"evidence"`
}

// said waits for the next event, which has to be of a type, and returns what it says.
func (s *stage) said(t *testing.T, kind string) saying {
	t.Helper()
	event := s.next(t)
	var data saying
	if err := event.Decode(&data); err != nil || event.Type != kind {
		t.Fatalf("%s instead of %s: %v", event.Type, kind, err)
	}
	return data
}

func TestTheEventAboutAnUnknownOutcomeCitesItsEntry(t *testing.T) {
	made := start(t)
	lost, fine := sent(), sent()
	lost.State, lost.Reason = execution.Unresolved, declaration.Timeout
	made.chain.set(true)
	made.settle(t, lost, fine)
	if err := made.Prove(t.Context()); err == nil {
		t.Error("proven while K13 does not answer")
	}
	// Whoever waits for the outcome of the other one does not wait for K13, and K16 does not either.
	if said := made.said(t, "k11.execution.done"); said != (saying{
		Execution: fine.ID, State: "done", Tool: "mail-gateway",
	}) {
		t.Errorf("%+v", said)
	}
	for range 2 {
		if heard := made.limits.next(t); !strings.HasSuffix(heard, " true") {
			t.Errorf("K16 hears %q", heard)
		}
	}
	made.chain.set(false)
	said := made.said(t, "k11.execution.unresolved")
	if said.Evidence.Sequence != 7 {
		t.Errorf("it cites %+v", said.Evidence)
	}
	said.Evidence = wire.EvidenceRef{}
	if said != (saying{
		Execution: lost.ID, Token: lost.Declared.Token.ID, Agent: lost.Declared.Acting, Tool: "mail-gateway",
		Resolved: "pending",
	}) {
		t.Errorf("%+v", said)
	}
}

func TestK16HearsLaterWhatItCannotHearNow(t *testing.T) {
	made := start(t)
	settled := sent()
	made.limits.set(true)
	made.settle(t, settled)
	made.next(t)
	made.proven(t, settled)
	made.limits.set(false)
	if heard := made.limits.next(t); !strings.Contains(heard, string(settled.Declared.Reservation)) {
		t.Errorf("K16 hears %q", heard)
	}
}

func TestADenialAfterThePermissionSaysSo(t *testing.T) {
	made := start(t)
	denied := sent().Declared
	denied.Decision = declaration.Decision{
		Rules:    []string{"baseline.text.account-number@1"},
		Evidence: wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)},
	}
	err := made.database.Write(t.Context(), func(tx pgx.Tx) error { return made.Refused(t.Context(), tx, denied) })
	if err != nil {
		t.Fatal(err)
	}
	if said := made.said(t, "k11.content.rejected"); said.Stage != "execution" {
		t.Errorf("stage %q", said.Stage)
	}
}
