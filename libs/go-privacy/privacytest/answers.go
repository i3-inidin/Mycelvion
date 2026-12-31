// What the stand-in answers: it takes confirmations and is asked for legal holds.

package privacytest

import (
	"context"
	"net/http"
	"reflect"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// refused is the result of an erasure for which a legal hold keeps the data.
const refused = "refused_legal_hold"

// final are the results that no other one follows.
var final = []string{"done", "nothing_held"}

// Confirmation is what a component has confirmed.
type Confirmation struct {
	Result string `json:"result"`
	// Round is the number of the asking that the component has acted on.
	Round        int                `json:"round"`
	Export       string             `json:"export_ref"`
	Evidence     []wire.EvidenceRef `json:"evidence"`
	Certificates []wire.ID          `json:"destruction_certificates"`
	Objects      []wire.ID          `json:"objects"`
	Note         string             `json:"note"`
}

// confirm takes a confirmation as the real K17 does.
func (k *K17) confirm(_ context.Context, asked *server.Request) (*server.Answer, error) {
	var said Confirmation
	if err := asked.Decode(&said); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.admit(asked); err != nil {
		return nil, err
	}
	found, known := k.requests[wire.ID(asked.Path["request"])]
	if !known {
		return nil, k.catalogue.New("invalid.not_found")
	}
	if fault := said.fault(found.Kind); fault != "" {
		return nil, k.catalogue.New("invalid.request", problem.WithDetail(fault))
	}
	if !found.takes(said) {
		return nil, k.catalogue.New("conflict.confirmed")
	}
	found.said = append(found.said, said)
	return server.JSON(http.StatusCreated, map[string]any{"evidence": reference()}), nil
}

// takes says whether a confirmation counts: it is the last one again, or one of this round after which
// another result can follow.
func (r *request) takes(said Confirmation) bool {
	if len(r.said) == 0 {
		return said.Round == r.Round
	}
	last := r.said[len(r.said)-1]
	if reflect.DeepEqual(last, said) {
		return true
	}
	return said.Round == r.Round && (last.Round < r.Round || !slices.Contains(final, last.Result))
}

// check answers which legal holds there are for a person.
func (k *K17) check(_ context.Context, asked *server.Request) (*server.Answer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.admit(asked); err != nil {
		return nil, err
	}
	person, found := wire.Pseudonym(asked.Query.Get("pseudonym")), []map[string]any{}
	k.asked[person]++
	if hold, held := k.holds[person]; held {
		found = append(found, map[string]any{"id": hold, "holders": []string{k.component}, "since": wire.Now()})
	}
	return server.JSON(http.StatusOK, found), nil
}

// admit refuses calls while K17 fails, and those for another purpose. The lock is held.
func (k *K17) admit(asked *server.Request) error {
	switch {
	case k.silent:
		return k.catalogue.New("unavailable.provider")
	case asked.Call.Purpose != privacy.Purpose:
		return k.catalogue.New("forbidden.denied")
	}
	return nil
}

// fault says why K17 does not take a confirmation for a kind of request; empty means that it does.
func (c Confirmation) fault(kind privacy.Kind) string {
	switch {
	case c.Result == refused && kind != privacy.Erasure:
		return "a legal hold only keeps data from an erasure"
	case c.Export != "" && kind != privacy.Access:
		return "only an access request hands data over"
	case c.Export == "" && kind == privacy.Access && c.Result == "done":
		return "nobody can fetch the data of the person"
	case len(c.Objects) > 0 && c.Result != "partial":
		return "objects are only open in a partial result"
	}
	return ""
}

// reference returns a reference to an entry that is in no chain.
func reference() wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("test"))}
}
