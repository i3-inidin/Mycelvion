// What the stand-in answers: it takes confirmations, names those that it has, and is asked for legal holds and
// whether a request still counts.

package privacytest

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"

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
	// Repeated is when the component has learned that it has to erase again.
	Repeated wire.Timestamp `json:"repeated"`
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
	if !said.Repeated.IsZero() && found.settled(said.Round) {
		found.again = append(found.again, said)
		return server.JSON(http.StatusCreated, map[string]any{"evidence": reference()}), nil
	}
	said.Repeated = wire.Timestamp{}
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

// settled says whether the last confirmation is an erasure in this round.
func (r *request) settled(round int) bool {
	if r.Kind != privacy.Erasure || r.rejected || len(r.said) == 0 {
		return false
	}
	last := r.said[len(r.said)-1]
	return last.Round == round && last.Result != refused
}

// last returns the round of the last confirmation, or 0.
func (r *request) last() int {
	if len(r.said) == 0 {
		return 0
	}
	return r.said[len(r.said)-1].Round
}

// list names the erasures that the component has confirmed, one on a page. The time does not count, because
// everything in a test is newer than the overlap.
func (k *K17) list(_ context.Context, asked *server.Request) (*server.Answer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.admit(asked); err != nil {
		return nil, err
	}
	after, found := wire.ID(asked.Query.Get("after")), []*request{}
	for _, each := range k.requests {
		if each.settled(each.last()) && each.Request > after {
			found = append(found, each)
		}
	}
	slices.SortFunc(found, func(a, b *request) int { return strings.Compare(string(a.Request), string(b.Request)) })
	page := map[string]any{"erasures": []any{}}
	if len(found) > 0 {
		first := found[0]
		page["erasures"] = []any{map[string]any{
			"request": first.Request, "subject": first.Subject, "due": first.Due, "round": first.last(),
		}}
		if len(found) > 1 {
			page["next"] = first.Request
		}
	}
	return server.JSON(http.StatusOK, page), nil
}

// still says whether the component may act on a request.
func (k *K17) still(_ context.Context, asked *server.Request) (*server.Answer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.admit(asked); err != nil {
		return nil, err
	}
	request := wire.ID(asked.Path["request"])
	k.checked[request]++
	found, known := k.requests[request]
	if !known {
		return nil, k.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, map[string]any{"wanted": !found.rejected}), nil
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
