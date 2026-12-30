// The report about a policy set in shadow mode (operation shadowReport).

package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// shadowReport is ShadowReport of the contract.
type shadowReport struct {
	Version  int                `json:"version"`
	Since    wire.Timestamp     `json:"since"`
	Compared int                `json:"compared"`
	Skipped  int                `json:"skipped"`
	Allowed  []shadowDifference `json:"newly_allowed"`
	Denied   []shadowDifference `json:"newly_denied"`
}

// shadowDifference is ShadowDifference of the contract.
type shadowDifference struct {
	Action string `json:"action"`
	Rule   string `json:"rule,omitzero"`
	Count  int    `json:"count"`
}

// shadowReport answers with what a version in shadow mode would change, the most frequent first.
func (a *Answers) shadowReport(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, err := a.Policies.Report(ctx, request.Call, request.Path["set"])
	if err != nil {
		return nil, refuse(err)
	}
	answer := shadowReport{
		Version: found.Number, Since: found.Since, Compared: found.Compared, Skipped: found.Skipped,
	}
	for change, count := range found.Changed {
		difference := shadowDifference{Action: change.Action, Rule: change.Rule, Count: count}
		if change.Allowed {
			answer.Allowed = append(answer.Allowed, difference)
		} else {
			answer.Denied = append(answer.Denied, difference)
		}
	}
	slices.SortFunc(answer.Allowed, order)
	slices.SortFunc(answer.Denied, order)
	return server.JSON(http.StatusOK, answer), nil
}

// order puts frequent differences first, and equally frequent ones into the order of their names.
func order(one, other shadowDifference) int {
	return cmp.Or(
		cmp.Compare(other.Count, one.Count), strings.Compare(one.Action, other.Action),
		strings.Compare(one.Rule, other.Rule))
}
