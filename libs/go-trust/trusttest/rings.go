// Rings of people in the stand-in for K18: only their person opens them, and they can be destroyed.

package trusttest

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// backups is how long the stand-in keeps the backups of its key store.
const backups = 30 * 24 * time.Hour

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

// Hold says whether a legal hold keeps a ring. K18 does not destroy it then for an erasure or at the end
// of retention.
func (v *Vault) Hold(ring keys.Ring, held bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.held[ring.ID()] = held
}

// Delay says whether the key store behind the stand-in is slow. As long as it is, a ring that is destroyed
// is only locked, and its certificate says requested.
func (v *Vault) Delay(slow bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.late = slow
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

// keyOf returns the newest key of a ring: k13.person/p-…/2026/standard has k13.person/p-…-2026-standard@1,
// and the next version after its destruction. The caller holds the lock.
func (v *Vault) keyOf(ring string) string {
	purpose, rest, _ := strings.Cut(ring, "/")
	name := purpose + "/" + strings.ReplaceAll(rest, "/", "-") + "@"
	version := 1
	for v.ended[name+strconv.Itoa(version)] != nil {
		version++
	}
	return name + strconv.Itoa(version)
}

// gone refuses a key that is destroyed, or locked because it soon will be. The caller holds the lock.
func (v *Vault) gone(key string) error {
	switch made := v.ended[key]; {
	case made == nil:
		return nil
	case made["state"] == keys.Requested:
		return v.catalogue.New("forbidden.state")
	}
	return v.catalogue.New("forbidden.destroyed")
}

// destroy forgets the key of a ring. A repeat for the same process gets the same certificate as it is by
// then.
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
	made, repeated := v.destroyed[process]
	if !repeated {
		name := v.keyOf(order.Ring)
		if _, known := v.wrapping[name]; !known {
			return nil, v.catalogue.New("invalid.not_found")
		}
		if v.held[order.Ring] && slices.Contains(afterHolds, order.Reason) {
			return nil, v.catalogue.New("conflict.legal_hold")
		}
		delete(v.wrapping, name)
		made = map[string]any{
			"id": wire.NewID(), "ring": order.Ring, "state": keys.Requested, "requested": wire.Now(), "grade": "N2",
		}
		v.destroyed[process], v.ended[name] = made, made
	}
	if made["state"] == keys.Requested && !v.late {
		now := wire.Now()
		made["state"], made["executed"], made["backup_free_from"] = keys.Executed, now, wire.At(now.Add(backups))
	}
	location := fmt.Sprintf("/v1/destructions/%s", made["id"])
	return server.JSON(http.StatusAccepted, maps.Clone(made)).WithHeader("Location", location), nil
}
