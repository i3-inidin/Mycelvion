package journal_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// The guardian has spoken after the outcome was stored as unknown. That is proven once more and told, but K16
// has counted the action already.
func TestAnOutcomeThatIsFoundOutLaterIsProvenAndTold(t *testing.T) {
	made := start(t)
	lost := sent()
	lost.State, lost.Reason, lost.Reference = execution.Unresolved, declaration.Timeout, ""
	made.settle(t, lost)
	made.proven(t, lost)
	made.said(t, "k11.execution.unresolved")
	made.limits.next(t)

	resolved := lost
	resolved.State, resolved.Reason, resolved.BlockReason = execution.Blocked, "", "limit"
	resolved.ResolvedBy, resolved.Ended = "guardian", lost.Ended.Add(time.Hour)
	err := made.database.Write(t.Context(), func(tx pgx.Tx) error { return made.Resolved(t.Context(), tx, resolved) })
	if err != nil {
		t.Fatal(err)
	}
	wanted := []string{
		`h.execution {"block_reason":"limit","content_hash":"CONTENT","execution":"EXECUTION",` +
			`"guarantee":"unverifiable","jti":"TOKEN","receipt_hash":"RECEIPT","resolved_by":"guardian",` +
			`"state":"blocked",` +
			`"user_context":"own_credentials"}`,
		`t.step {"attempt":1,"jti":"STEP-TOKEN","plan":"PLAN","result":"blocked","step":3}`,
	}
	if said := made.proven(t, resolved); !slices.Equal(said, wanted) {
		t.Errorf("%q\ninstead of\n%q", said, wanted)
	}
	said := made.said(t, "k11.execution.unresolved")
	if said.Evidence.Sequence != 7 {
		t.Errorf("it cites %+v", said.Evidence)
	}
	said.Evidence = wire.EvidenceRef{}
	if said != (saying{
		Execution: lost.ID, Token: lost.Declared.Token.ID, Agent: lost.Declared.Acting, Tool: "mail-gateway",
		Resolved: "blocked", By: "guardian",
	}) {
		t.Errorf("%+v", said)
	}

	// What K16 hears next is about the next execution.
	next := sent()
	made.settle(t, next)
	if heard := made.limits.next(t); !strings.Contains(heard, string(next.Declared.Reservation)) {
		t.Errorf("K16 hears %q", heard)
	}
}
