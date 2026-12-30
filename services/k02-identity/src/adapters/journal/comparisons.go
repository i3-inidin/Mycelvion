// Comparisons with the IDMs in the evidence chain.

package journal

import "github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"

// OfComparison returns the record of a comparison. Every person it has changed has an entry of their own.
func OfComparison(connection reconcile.Connection, result reconcile.Result) Record {
	finding := "none"
	if result.MissingGroup {
		finding = "mapped_group_missing"
	}
	return Record{Type: "k02.reconcile", Fields: map[string]any{
		"idm": connection.ID, "corrections": result.Corrections, "result": result.Outcome, "finding": finding,
	}}
}
