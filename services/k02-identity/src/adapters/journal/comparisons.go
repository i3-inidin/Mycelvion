// Comparisons with the IDMs in the evidence chain.

package journal

import "github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"

// missingGroup is how the contracts call a group of the configuration that the IDM does not have.
const missingGroup = "mapped_group_missing"

// OfComparison returns the record of a comparison. Every person it has changed has an entry of their own.
func OfComparison(connection reconcile.Connection, result reconcile.Result) Record {
	finding := "none"
	if result.MissingGroup {
		finding = missingGroup
	}
	return Record{Type: "k02.reconcile", Fields: map[string]any{
		"idm": connection.ID, "corrections": result.Corrections, "result": result.Outcome, "finding": finding,
	}}
}

// MissingGroup returns the event with which K21 makes somebody look at a missing group. It names only the
// connection; the health report has the groups.
func MissingGroup(connection reconcile.Connection) Event {
	return Event{Type: "k02.finding", Proven: true, Data: map[string]any{
		"finding": missingGroup, "reference": connection.ID,
	}}
}
