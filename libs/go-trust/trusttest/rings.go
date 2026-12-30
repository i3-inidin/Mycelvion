// Rings of people in the stand-in for K18: only their person opens them, and they can be destroyed.

package trusttest

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	// userBound are the purposes whose rings need the token of their person (K18 LLD 4.3).
	userBound = []string{"k02.order", "k12.user"}
	// afterHolds are the reasons for which K17 is asked for legal holds before (K17 LLD 3.1).
	afterHolds = []string{"data_subject_erasure", "retention_end"}
)

// destruction is a certificate, by the ring and the process it was made for.
type destruction struct {
	ring    string
	request wire.ID
}

// ofPerson refuses the ring of a person to everybody else, whatever else they may do.
func (v *Vault) ofPerson(request *server.Request, purpose, holder string) error {
	if !slices.Contains(userBound, purpose) {
		return nil
	}
	if token := request.Call.Token; token == nil || string(token.Subject) != holder {
		return v.catalogue.New("forbidden.denied")
	}
	return nil
}

// destroy forgets the key of a ring. A repeat for the same process gets the same certificate.
func (v *Vault) destroy(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Ring    string         `json:"ring"`
		Reason  string         `json:"reason"`
		Request wire.ID        `json:"request"`
		Checked wire.Timestamp `json:"hold_checked"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	if slices.Contains(afterHolds, order.Reason) && order.Checked.IsZero() {
		return nil, v.catalogue.New("invalid.request", problem.WithDetail("nobody has asked for legal holds"))
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	purpose, _, _ := strings.Cut(order.Ring, "/")
	if _, err := v.use("destroy", purpose); err != nil {
		return nil, err
	}
	process := destruction{order.Ring, order.Request}
	id, repeated := v.destroyed[process]
	if !repeated {
		name := keyOf(order.Ring)
		if _, known := v.wrapping[name]; !known {
			return nil, v.catalogue.New("invalid.not_found")
		}
		delete(v.wrapping, name)
		id = wire.NewID()
		v.destroyed[process] = id
	}
	return server.JSON(http.StatusAccepted, map[string]any{
		"id": id, "ring": order.Ring, "state": "executed", "requested": wire.Now(), "executed": wire.Now(),
		"grade": "N2",
	}).WithHeader("Location", "/v1/destructions/"+string(id)), nil
}
