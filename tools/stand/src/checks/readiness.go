// The readiness check of K18 on an installation that has gone through the steps of the installation guide
// (ADR-0032, stage 0).

package checks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

// everyUnit is the item of the installation guide about the units of the installation.
const everyUnit = "R-01"

// readiness is the part of a report that the stand looks at (contract k18.readiness.v1).
type readiness struct {
	Items []struct {
		ID     string `json:"id"`
		Result string `json:"result"`
		ToDo   string `json:"to_do"`
	} `json:"items"`
}

// Readiness lets the readiness check look at the installation. It must find every unit ready and nothing
// wrong, and for everything that it could not see it must say what somebody has to do.
func Readiness(ctx context.Context, stand *containers.Stand) error {
	if err := stand.Ready(ctx); err != nil {
		return fmt.Errorf("not every unit can do its work:\n%w", err)
	}
	text, err := stand.Readiness(ctx)
	if err != nil {
		return err
	}
	var report readiness
	if err := json.Unmarshal(text, &report); err != nil {
		return fmt.Errorf("read the report: %w", err)
	}
	return report.faults()
}

// faults says what is not as it has to be in an installation that lacks nothing.
func (r readiness) faults() error {
	var faults []error
	ready := false
	for _, item := range r.Items {
		switch {
		case item.Result == "fail":
			faults = append(faults, fmt.Errorf("%s has failed", item.ID))
		case item.Result != "pass" && item.ToDo == "":
			faults = append(faults, fmt.Errorf("%s is %s, and nobody learns what to do", item.ID, item.Result))
		}
		ready = ready || item.ID == everyUnit && item.Result == "pass"
	}
	if !ready {
		faults = append(faults, errors.New("the check has not found every unit ready"))
	}
	return errors.Join(faults...)
}
