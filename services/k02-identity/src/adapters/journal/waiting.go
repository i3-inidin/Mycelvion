// What may wait in the outbox: the entries about what K02 does by itself (K02 LLD 7.2).

package journal

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// The types of the entries that wait, and the change of a delegation that has ended.
const (
	personType     = "k02.person"
	comparisonType = "k02.reconcile"
	delegationType = "k02.delegation"
	revoked        = "revoked"
)

// mayWait reports whether an entry can wait in the outbox. An erasure and what people decide are proven at once.
// Whoever could write into the outbox would otherwise have something proven that nobody has decided.
func mayWait(kind string, fields jsontext.Value) bool {
	var about struct {
		Change string          `json:"change"`
		Reason delegations.End `json:"reason"`
	}
	if json.Unmarshal(fields, &about) != nil {
		return false
	}
	switch kind {
	case comparisonType:
		return true
	case personType:
		return about.Change != string(directory.PersonErased)
	case delegationType:
		return about.Change == revoked && byItself[about.Reason]
	}
	return false
}

// byItself has the reasons for which K02 ends a delegation by itself: something it rests on is gone.
var byItself = map[delegations.End]bool{
	delegations.Deprovisioned: true, delegations.AreaChange: true, delegations.AgentRetired: true,
}
