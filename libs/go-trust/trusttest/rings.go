// Rings of people in the stand-in for K18: only their person opens them, and they can be destroyed.

package trusttest

import (
	"context"
	"crypto/cipher"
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

// Unrecord says whether K13 is away from the stand-in. As long as it is, a ring is destroyed and its certificate has
// no place in the evidence chain.
func (v *Vault) Unrecord(away bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.unrecorded = away
}

// Clock sets the clock of the certificates, for a unit that runs by one of its own.
func (v *Vault) Clock(now func() time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.now = now
}

// Forget lets the stand-in know nothing about a ring any more, as after a restore of K18 to a backup from before
// the ring was made.
func (v *Vault) Forget(ring keys.Ring) {
	v.mu.Lock()
	defer v.mu.Unlock()
	id := ring.ID()
	name, _ := v.newest(id)
	maps.DeleteFunc(v.wrapping, func(key string, _ cipher.AEAD) bool { return strings.HasPrefix(key, name) })
	maps.DeleteFunc(v.ended, func(key string, _ map[string]any) bool { return strings.HasPrefix(key, name) })
	maps.DeleteFunc(v.destroyed, func(made destruction, _ map[string]any) bool { return made.ring == id })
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

// newest returns the name that all keys of a ring share, and the version that it has or gets next:
// k13.person/p-…/2026/standard has k13.person/p-…-2026-standard@1, and the next one after its destruction.
// The caller holds the lock.
func (v *Vault) newest(ring string) (name string, version int) {
	purpose, rest, _ := strings.Cut(ring, "/")
	name = purpose + "/" + strings.ReplaceAll(rest, "/", "-") + "@"
	version = 1
	for v.ended[name+strconv.Itoa(version)] != nil {
		version++
	}
	return name, version
}

// keyOf returns the newest key of a ring. The caller holds the lock.
func (v *Vault) keyOf(ring string) string {
	name, version := v.newest(ring)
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

// Compromise destroys the key of a ring alone, as somebody orders it when others may know this key. The ring
// has no certificate of its own then. It says whether there was a key.
func (v *Vault) Compromise(ring keys.Ring) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	name, version := v.newest(ring.ID())
	key := name + strconv.Itoa(version)
	if _, exists := v.wrapping[key]; !exists {
		return false
	}
	delete(v.wrapping, key)
	made := v.certificate([]int{version}, "compromise", wire.NewID())
	made["key"] = key
	v.execute(made)
	v.ended[key] = made
	return true
}

// certificate returns one about versions of a key that are only locked yet. The caller holds the lock.
func (v *Vault) certificate(versions []int, reason string, request wire.ID) map[string]any {
	return map[string]any{
		"id": wire.NewID(), "versions": versions, "reason": reason, "request": request,
		"state": keys.Requested, "requested": wire.At(v.now()), "grade": "N2",
	}
}

// execute writes into a certificate that the key store has destroyed the versions. The caller holds the lock.
func (v *Vault) execute(made map[string]any) {
	now := v.now()
	made["state"], made["executed"], made["backup_free_from"] = keys.Executed, wire.At(now), wire.At(now.Add(backups))
}

// ending is the order to destroy a ring.
type ending struct {
	Ring    string         `json:"ring"`
	Reason  string         `json:"reason"`
	Request wire.ID        `json:"request"`
	Checked wire.Timestamp `json:"hold_checked"`
}

// destroy forgets the key of a ring. A repeat for the same process gets the same certificate as it is by
// then.
func (v *Vault) destroy(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order ending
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
	made, repeated := v.destroyed[destruction{order.Ring, order.Request}]
	if !repeated {
		var err error
		if made, err = v.end(order); err != nil {
			return nil, err
		}
	}
	if made["state"] == keys.Requested && !v.late {
		v.execute(made)
	}
	if made["state"] == keys.Executed && made["evidence"] == nil && !v.unrecorded {
		place, hash := uint64(len(v.ended)), wire.SHA256(fmt.Append(nil, made["id"]))
		made["evidence"] = wire.EvidenceRef{Sequence: place, Hash: hash}
	}
	location := fmt.Sprintf("/v1/destructions/%s", made["id"])
	return server.JSON(http.StatusAccepted, maps.Clone(made)).WithHeader("Location", location), nil
}

// end ends a ring for a process that has not done so before. When nothing of the ring is left, the process
// gets the certificate that says so, whoever asked for it. When data ends, only one that says that counts:
// a ring that went for another reason, or key by key, gets another one. The end of data names all versions
// that the ring ever had (K18 LLD 4.8). The caller holds the lock.
func (v *Vault) end(order ending) (map[string]any, error) {
	name, version := v.newest(order.Ring)
	endsData, isLeft := slices.Contains(afterHolds, order.Reason), true
	if _, exists := v.wrapping[name+strconv.Itoa(version)]; !exists {
		version--
		last := v.ended[name+strconv.Itoa(version)]
		if last == nil {
			return nil, v.catalogue.New("invalid.not_found")
		}
		// What is only locked is still there for another process.
		isLeft = last["state"] == keys.Requested
		reason, _ := last["reason"].(string)
		if !isLeft && last["ring"] == order.Ring && (!endsData || slices.Contains(afterHolds, reason)) {
			return last, nil
		}
	}
	if endsData && v.held[order.Ring] {
		return nil, v.catalogue.New("conflict.legal_hold")
	}
	first := version
	if endsData || !isLeft {
		first = 1
	}
	var versions []int
	for each := first; each <= version; each++ {
		versions = append(versions, each)
	}
	made, key := v.certificate(versions, order.Reason, order.Request), name+strconv.Itoa(version)
	made["ring"] = order.Ring
	if !isLeft {
		v.execute(made)
	}
	delete(v.wrapping, key)
	v.destroyed[destruction{order.Ring, order.Request}], v.ended[key] = made, made
	return made, nil
}
