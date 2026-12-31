// What the evidence chain says about one policy set.

package provenance

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// line has the versions of a set.
type line struct {
	// area is the one to which the name belongs since the first proposal.
	area     wire.Area
	versions map[int]record
	// last is the highest number of a version.
	last int
	// inForce is the version that held after the last switch that has ended; zero for none.
	inForce int
	// epoch is the one in which people have put that version into force.
	epoch uint64
	// begun are the switches since then. Their entries are older than the change, which may have failed.
	begun []Proof
}

// record is what people have done with a version.
type record struct {
	hash     wire.Hash
	proposer wire.Pseudonym
	// approved says that somebody else has approved these rules, and nobody has rejected them since.
	approved bool
}

// take adds an entry. One that nobody understands is an error: without it K03 might believe too much.
func (l *line) take(proof Proof) error {
	found := l.versions[proof.Version]
	switch proof.Change {
	case lifecycle.ToPropose:
		l.area = cmp.Or(l.area, proof.Area)
		found = record{hash: proof.Hash, proposer: proof.Person}
	case lifecycle.ToApprove:
		found.approved = found.proposer != "" && proof.Person != "" && proof.Person != found.proposer &&
			proof.Hash == found.hash
	case lifecycle.ToReject:
		found.approved = false
	case lifecycle.ToActivate, lifecycle.ToRollBack:
		l.begun = append(l.begun, proof)
	case InForce:
		// An instance can be late. What it says about a switch does not count after the end of a later one.
		ends := func(begun Proof) bool { return begun.Leaf == proof.Switch }
		if index := slices.IndexFunc(l.begun, ends); index >= 0 {
			l.epoch = l.since(proof.Version)
			l.inForce, l.begun = proof.Version, l.begun[index+1:]
		}
	case lifecycle.ToShadow:
	default:
		return fmt.Errorf("a policy set with the unknown change %q", proof.Change)
	}
	l.versions[proof.Version], l.last = found, max(l.last, proof.Version)
	return nil
}

// since returns the epoch in which people have put a version into force that can be the one in force. A switch
// that has failed leaves the version before it, and nobody has decided anew about that.
func (l *line) since(version int) uint64 {
	for _, begun := range slices.Backward(l.begun) {
		if begun.Version == version {
			return begun.Epoch
		}
	}
	return l.epoch
}

// approves returns why the chain does not know a version as an approved one, or nil.
func (l *line) approves(version lifecycle.Version) error {
	if err := version.Intact(); err != nil {
		return err
	}
	found := l.versions[version.Number]
	switch {
	case found.proposer == "":
		return contradiction("nobody has proposed version %d of %s", version.Number, version.Set)
	case l.area != version.Area:
		return contradiction("%s is a set of the area %s", version.Set, l.area)
	case found.hash != version.Hash:
		return contradiction("version %d of %s was proposed with other rules", version.Number, version.Set)
	case !found.approved:
		return contradiction("no second person has approved version %d of %s, or it was rejected since",
			version.Number, version.Set)
	}
	return nil
}

// holds returns why a version cannot be the one in force, or nil.
func (l *line) holds(version lifecycle.Version) error {
	if err := l.approves(version); err != nil {
		return err
	}
	isBegun := slices.ContainsFunc(l.begun, func(begun Proof) bool { return begun.Version == version.Number })
	switch {
	case l.inForce == version.Number || isBegun:
		return nil
	case l.inForce == 0:
		return contradiction("nobody has put version %d of %s into force", version.Number, version.Set)
	}
	return contradiction("version %d of %s is in force, not version %d", l.inForce, version.Set, version.Number)
}

// dispute says what the chain has in an area instead of the version in force in the store; that is zero when there
// is none. A set belongs to one area, so the others do not learn which version it has there.
func (l *line) dispute(area wire.Area, stored int, why error) lifecycle.Dispute {
	found := lifecycle.Dispute{Why: why, Stored: stored}
	if area == l.area && l.inForce != 0 {
		found.Proven, found.Hash = l.inForce, l.versions[l.inForce].hash
	}
	return found
}

// contradiction returns an error about the store.
func contradiction(format string, arguments ...any) error {
	return fmt.Errorf("%w: %s", lifecycle.ErrUnproven, fmt.Sprintf(format, arguments...))
}
