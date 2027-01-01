// What delegations lead to (K02 LLD part 5, 2).

package journal

import (
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
)

// OfDelegation returns the record of a new delegation. Of the reason it has only the code.
func OfDelegation(made delegations.Delegation) (Record, error) {
	fields, err := aboutDelegation(made, "created", made.Reason.Code)
	if err != nil {
		return Record{}, err
	}
	return Record{Type: delegationType, Person: made.Delegator, Fields: fields, Events: []Event{{
		Type: "k02.delegation.created", Proven: true, Data: map[string]any{
			"delegation": made.ID, "delegator": made.Delegator, "agent": made.Agent, "scopes": made.Scopes,
			"mode": made.Mode, "autonomy": made.Autonomy, "expires": made.Expires,
		},
	}}}, nil
}

// OfDelegationEnd returns the record of a delegation that somebody or K02 has ended, with the time of the
// cut-off. Its principal is the delegator, unless somebody asks for the end; then their token names them.
func OfDelegationEnd(ended delegations.Delegation, cut time.Time) (Record, error) {
	fields, err := aboutDelegation(ended, revoked, string(ended.RevokedReason))
	if err != nil {
		return Record{}, err
	}
	return Record{Type: delegationType, Person: ended.Delegator, Fields: fields, Events: []Event{
		{Type: "k02.delegation.revoked", Proven: true, Data: map[string]any{
			"delegation": ended.ID, "agent": ended.Agent, "reason": ended.RevokedReason,
		}},
		{Type: "k02.revocation", Data: map[string]any{
			"kind": "delegation", "id": ended.ID, "revoked_before": wire.At(cut),
		}},
	}}, nil
}

// aboutDelegation returns the fields of an entry about a delegation.
func aboutDelegation(about delegations.Delegation, change, reason string) (map[string]any, error) {
	scopes, err := wire.Canonical(about.Scopes)
	if err != nil {
		return nil, fmt.Errorf("scopes of the delegation %s: %w", about.ID, err)
	}
	return map[string]any{
		"delegation": about.ID, "change": change, "agent": about.Agent, "scope_hash": wire.SHA256(scopes),
		"mode": about.Mode, "sign_in_hash": about.SignIn.Assertion, "autonomy": about.Autonomy,
		"expires": about.Expires, "reason": reason,
	}, nil
}
