// Sign-ins in the evidence chain.

package journal

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// catchUp bounds how long somebody waits for the entries of earlier changes.
const catchUp = 10 * time.Second

// signIn has the fields of k02.sign-in (contract k13.event-types.v1).
type signIn struct {
	IDM    string        `json:"idm"`
	Method string        `json:"method"`
	Result string        `json:"result"`
	Reason signin.Reason `json:"reason,omitzero"`
	// NamesKept says why the directory has not taken over the names that the IDM said.
	NamesKept string `json:"names_kept,omitzero"`
}

// SignedIn implements signin.Records. A sign-in rests on what the directory knows, so every earlier
// change of it is in the evidence chain first (K02 LLD 7.2). The result of a sign-in must not leave
// before its entry is durable (I-03), so the entry does not go through the outbox.
func (j *Journal) SignedIn(ctx context.Context, outcome signin.Outcome) (wire.EvidenceRef, error) {
	fields := signIn{IDM: outcome.Connection, Method: "oidc", Result: "success", Reason: outcome.Reason}
	if outcome.Reason != "" {
		fields.Result = "refused"
	}
	if outcome.Unnamed {
		fields.NamesKept = "key_halted"
	}
	if err := j.CatchUp(ctx); err != nil {
		return wire.EvidenceRef{}, err
	}
	return j.chain.Write(ctx, evidence.Entry{Type: "k02.sign-in", Principal: outcome.Principal, Fields: fields})
}

// CatchUp waits until every change so far is in the evidence chain.
func (j *Journal) CatchUp(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, catchUp)
	defer cancel()
	return j.entries.Flush(ctx)
}
