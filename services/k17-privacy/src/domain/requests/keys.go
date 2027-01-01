// The keys of the person that K18 destroys at the end of an erasure (K17 LLD 3.4).

package requests

import (
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// KeyService is the component that destroys keys. It is no holder, but a request waits for it too.
const KeyService = "k18"

// firstYear is the year in which the platform began. The evidence chain has no ring of an earlier one.
const firstYear = 2026

// classes are the retention classes of the evidence chain (K13 LLD 2.3). An installation can change how
// long they last, so K17 names every one.
var classes = []string{"short", "standard", "long"}

// Rings are the keys of one purpose that belong to the person, as the registry of the holders has them.
type Rings struct {
	Purpose string
	// ByYear says that there is a ring for every year and retention class of the evidence chain.
	ByYear bool
	// Began is when the evidence chain began: it has no ring of an earlier year. The zero time says that nobody
	// knows, and then the person can have one of every year since the first one.
	Began time.Time
}

// Since returns the holders with their rings when the evidence chain of the installation began at a time.
func Since(holders []Holder, began time.Time) []Holder {
	known := slices.Clone(holders)
	for index, holder := range known {
		known[index].Rings = slices.Clone(holder.Rings)
		for place := range holder.Rings {
			known[index].Rings[place].Began = began
		}
	}
	return known
}

// Ring is one key of the person. Year and Class are only set for the evidence chain.
type Ring struct {
	Purpose string
	Year    int
	Class   string
}

// KeyState is how far the destruction of a ring is.
type KeyState string

// The states of the contract. Those from requested to failed are of the certificate.
const (
	KeyWaiting   KeyState = "waiting"
	KeyRequested KeyState = "requested"
	KeyExecuted  KeyState = "executed"
	KeyComplete  KeyState = "complete"
	KeyFailed    KeyState = "failed"
	KeyMissing   KeyState = "nothing_held" // K18 knows of none; a restore before the erasure can have lost it
	KeyHeld      KeyState = "refused_legal_hold"
	// KeyContradicted is a key with a certificate of which K18 has said since that there never was one.
	KeyContradicted KeyState = "contradicted"
)

// Key is an order to K18 to destroy a ring.
type Key struct {
	Ring
	// Process is the name of the order at K18. A repeat with the same one destroys nothing more and
	// returns the same certificate.
	Process wire.ID
	State   KeyState
	// Asked is when K18 has answered the last time.
	Asked       time.Time
	Certificate Certificate
}

// Certificate is the proof of K18 that a ring is destroyed. It counts as one when it has its place in the evidence
// chain: a restore of K18 to a time before the destruction brings the ring back, and only from there does K18 learn
// that it has to go again.
type Certificate struct {
	ID wire.ID `json:"id"`
	// Executed is when the key store had destroyed the ring, and BackupFreeFrom from when on no backup has
	// it either.
	Executed       wire.Timestamp `json:"executed,omitzero"`
	BackupFreeFrom wire.Timestamp `json:"backup_free_from,omitzero"`
	// Evidence is the entry of K18 about it. It can come later than Executed.
	Evidence wire.EvidenceRef `json:"evidence,omitzero"`
	// Text is the certificate as K18 has sent it.
	Text string `json:"text"`
}

// all returns the rings of the purpose that there can be by now. K13 takes the year of a ring from its clock, in UTC. A
// beginning that is still to come shows that a clock is or was wrong, so it leaves out no year, whatever year it names.
func (r Rings) all(now time.Time) []Ring {
	if !r.ByYear {
		return []Ring{{Purpose: r.Purpose}}
	}
	var found []Ring
	first, last := firstYear, now.UTC().Year()
	if !r.Began.After(now) {
		first = max(first, r.Began.UTC().Year())
	}
	for year := first; year <= last; year++ {
		for _, class := range classes {
			found = append(found, Ring{r.Purpose, year, class})
		}
	}
	return found
}

// Answer records what K18 has said about the order. K17 asks again only as long as the evidence chain does not have
// the destruction. If K18 says then that there never was a key of which it has given a certificate, it has lost both,
// and nobody knows whether the key can come back. So the certificate stays, and people have to look.
func (k *Key) Answer(state KeyState, certificate Certificate, now time.Time) {
	if state == KeyMissing && k.Certificate.ID != "" {
		k.State, k.Asked = KeyContradicted, now
		return
	}
	k.State, k.Certificate, k.Asked = state, certificate, now
}

// StateAt returns the state at a time. K18 has said from when on no backup has the ring, so nobody has to
// ask it again.
func (k *Key) StateAt(now time.Time) KeyState {
	free := k.Certificate.BackupFreeFrom
	if k.State == KeyExecuted && !free.IsZero() && !now.Before(free.Time) {
		return KeyComplete
	}
	return k.State
}

// destroyed says whether the key store has destroyed the ring, with or without an entry about it.
func (k *Key) destroyed() bool { return k.State == KeyExecuted || k.State == KeyComplete }

// gone says whether the ring is destroyed for good, or K18 knows of none. Without the entry of K18 a restore can bring
// back a destroyed one, so K17 goes on asking.
func (k *Key) gone() bool {
	return k.State == KeyMissing || k.destroyed() && k.Certificate.Evidence != (wire.EvidenceRef{})
}

// open says whether the order can still destroy a ring that somebody makes now.
func (k *Key) open() bool { return k.State == KeyWaiting || k.State == KeyHeld }

// kept says whether a legal hold keeps the data of the component that has the ring: one of K17, or one
// that only the component knows.
func (r *Request) kept(key *Key, held []string) bool {
	component, _, _ := strings.Cut(key.Purpose, ".")
	part := r.Part(component)
	return slices.Contains(held, component) || part != nil && part.State == PartRefused
}

// addKeys adds an order for every ring that the person can have by now and that has none.
func (r *Request) addKeys(holders []Holder, now time.Time) {
	for _, holder := range holders {
		for _, rings := range holder.Rings {
			for _, ring := range rings.all(now) {
				if !slices.ContainsFunc(r.Keys, func(each Key) bool { return each.Ring == ring }) {
					r.Keys = append(r.Keys, Key{Ring: ring, Process: r.ID, State: KeyWaiting})
				}
			}
		}
	}
}

// renew orders a second destruction of every ring that K18 has destroyed or not found, because something
// could come under the pseudonym since then.
func (r *Request) renew() {
	for _, key := range slices.Clone(r.Keys) {
		if !slices.ContainsFunc(r.Keys, func(each Key) bool { return each.Ring == key.Ring && each.open() }) {
			r.Keys = append(r.Keys, Key{Ring: key.Ring, Process: wire.NewID(), State: KeyWaiting})
		}
	}
}

// Destroys says whether the time has come for the keys of the person: every holder of an erasure has confirmed.
func (r *Request) Destroys() bool { return r.Kind == Erasure && r.confirmed() }

// Orders returns what K18 gets to destroy now. Held are the holders whose data a legal hold keeps: their
// rings wait for its end. Nothing is destroyed before every holder has confirmed, because an entry about
// the person that comes later would make a new ring.
func (r *Request) Orders(holders []Holder, held []string, now time.Time) []*Key {
	if !r.Destroys() {
		return nil
	}
	r.addKeys(holders, now)
	var due []*Key
	for index := range r.Keys {
		key := &r.Keys[index]
		switch {
		case key.gone() || key.State == KeyHeld:
		case key.State == KeyWaiting && r.kept(key, held):
			key.State = KeyHeld
		default:
			due = append(due, key)
		}
	}
	return due
}

// releaseKeys lets the rings go that no legal hold keeps any more. It says whether there are any. A ring
// that K18 has refused, for a hold that K17 does not know, waits for an hour.
func (r *Request) releaseKeys(held []string, now time.Time) bool {
	released := false
	for index := range r.Keys {
		key := &r.Keys[index]
		if key.State == KeyHeld && !r.kept(key, held) && !now.Before(key.Asked.Add(apart)) {
			key.State, released = KeyWaiting, true
		}
	}
	return released
}

// confirmed says whether every holder has done its part, as far as no legal hold keeps data.
func (r *Request) confirmed() bool {
	return !slices.ContainsFunc(r.Parts, func(each Part) bool {
		return each.State == PartWaiting || each.State == PartPartial
	})
}

// keepsKeys says whether a legal hold keeps a ring.
func (r *Request) keepsKeys() bool {
	return slices.ContainsFunc(r.Keys, func(each Key) bool { return each.State == KeyHeld })
}

// left says whether there are rings that K18 still has to destroy and that no legal hold keeps.
func (r *Request) left() bool {
	return slices.ContainsFunc(r.Keys, func(each Key) bool { return !each.gone() && each.State != KeyHeld })
}

// Unrecorded says whether the key store has destroyed a ring and the evidence chain has not had that for too long a
// time.
func (r *Request) Unrecorded(now time.Time) bool {
	return slices.ContainsFunc(r.Keys, func(each Key) bool {
		return each.destroyed() && !each.gone() && !now.Before(each.Certificate.Executed.Add(soon))
	})
}

// Contradicted says whether K18 has given a certificate of a ring and has said since that there never was one.
func (r *Request) Contradicted() bool {
	return slices.ContainsFunc(r.Keys, func(each Key) bool { return each.State == KeyContradicted })
}

// Destroyed says whether an erasure has left nothing: every holder has erased, and no ring of the person
// is there any more or can come back with K18.
func (r *Request) Destroyed() bool { return r.Kind == Erasure && r.State() == Closing && !r.left() }

// Certified returns the certificates of the rings that K18 has destroyed, each once. Two orders can have the
// same one: K18 answers with the last certificate when nothing of a ring is left (K18 LLD 4.8).
func (r *Request) Certified() []Certificate {
	var found []Certificate
	for _, each := range r.Keys {
		made := each.Certificate
		if made.ID != "" && !slices.ContainsFunc(found, func(one Certificate) bool { return one.ID == made.ID }) {
			found = append(found, made)
		}
	}
	return found
}

// Certificates returns the names of these certificates.
func (r *Request) Certificates() []wire.ID {
	found := []wire.ID{}
	for _, each := range r.Certified() {
		found = append(found, each.ID)
	}
	return found
}
