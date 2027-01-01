// Tests of the erasure of somebody who has let agents do much (K02 LLD 3.7; part 5, 2).

package main

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// manyMore is how many delegations somebody gets in addition: their ends do not fit into one call to K13.
const manyMore = 600

// busy returns somebody with many delegations.
func (s *stage) busy(inside *store.Store) wire.Pseudonym {
	s.t.Helper()
	person, ids := privacytest.Somebody(), make([]string, manyMore)
	s.know(inside, person)
	for index := range ids {
		ids[index] = string(wire.NewID())
	}
	execute(s.t, inside, `INSERT INTO delegation (id, delegator, agent, area, scopes, reason_code, mode, autonomy,
  expires, sign_in_hash, signed_in, class, methods, idm_class, evidence_sequence, evidence_hash)
SELECT made, delegator, agent, area, scopes, reason_code, mode, autonomy, expires, sign_in_hash, signed_in, class,
  methods, idm_class, evidence_sequence, evidence_hash
FROM delegation, unnest($2::text[]) AS made WHERE delegator = $1`, string(person), ids)
	return person
}

// open returns how many delegations of a person have not ended.
func (s *stage) open(inside *store.Store, person wire.Pseudonym) (count int) {
	s.t.Helper()
	err := inside.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), "SELECT count(*) FROM delegation WHERE delegator = $1 AND revoked_at IS NULL",
			string(person)).Scan(&count)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return count
}

// When K13 takes the first ends and not the others, nothing has happened to the person or a delegation. The entries
// stand without an effect, and the next attempt proves everything again.
func TestManyDelegationsEndWithOneErasureOrNotAtAll(t *testing.T) {
	stage := start(t)
	inside := stage.inside()
	person := stage.busy(inside)
	const taken = 500
	stage.Chain.FailAfter(taken, "halted.provider")
	request := stage.k17.Open(t, privacy.Erasure, person)
	privacytest.AwaitNotice(t, stage.unit.Report, true)
	if ended := stage.delegated(); len(ended) != taken {
		t.Errorf("the evidence chain has the end of %d delegations", len(ended))
	}
	if open := stage.open(inside, person); !has(t, inside, person) || open != manyMore+1 {
		t.Errorf("the person has %d delegations left", open)
	}
	stage.Chain.Fail("")
	if said := stage.k17.Confirmed(t, request, 1); said.Result != "done" || len(said.Evidence) != 1 {
		t.Errorf("confirmed %+v", said)
	}
	ended := stage.delegated()
	if len(ended) != taken+manyMore+1 || ended[len(ended)-1] != string(person)+" revoked erasure" {
		t.Errorf("the evidence chain has the end of %d delegations", len(ended))
	}
	if has(t, inside, person) {
		t.Error("the person or a delegation is still there")
	}
}
