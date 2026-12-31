// The readiness check of K18, as a person starts it (K18 LLD 5.5): a program from its image that asks the
// running installation over its contracts and writes a report.

package containers

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	// checker is the name of the readiness check: of its image, of its container and in its certificate.
	checker = "k18-installer"
	// readinessFiles is the directory for what the check reads and writes, and readinessPlace where it finds it.
	readinessFiles = "readiness"
	readinessPlace = "/run/readiness/"
)

// readiness returns the container of the check. It has a profile, so that Compose runs it only when the
// stand asks for it.
func (s *Stand) readiness() service {
	described := s.container(checker, "mycelvion/"+checker+":"+s.tag)
	described.Profiles = []string{checker}
	described.Volumes = []volume{
		s.input("enrolment/"+checker, "/run/enrolment"), s.mount(readinessFiles, "/run/readiness"),
	}
	return described
}

// Readiness lets the check look at the installation and returns its report (k18.readiness.v1). A report that
// something is wrong or unknown is no error.
func (s *Stand) Readiness(ctx context.Context) ([]byte, error) {
	if err := s.prepareReadiness(ctx); err != nil {
		return nil, err
	}
	err := s.once(ctx, checker, []string{
		"/unit", "readiness", "-bundle-key", "/run/enrolment/bundle-key.pem", "-state", readinessPlace + "identity.pem",
		"-report", readinessPlace + "report.json", readinessPlace + "installation.json",
	})
	var ended *exec.ExitError
	if err != nil && !errors.As(err, &ended) {
		return nil, err
	}
	report, missing := os.ReadFile(s.path(readinessFiles, "report.json"))
	if missing != nil {
		return nil, fmt.Errorf("the readiness check wrote no report: %w", errors.Join(err, missing))
	}
	return report, nil
}

// prepareReadiness writes what the check needs and removes the report of an earlier one. The stand itself has
// used the credential of the check, so the check gets the certificate that came of it.
func (s *Stand) prepareReadiness(ctx context.Context) error {
	if _, err := s.Identity(ctx, checker); err != nil {
		return err
	}
	own, err := os.ReadFile(s.path("acting", checker+".pem"))
	if err != nil {
		return err
	}
	described, err := json.Marshal(s.described(), json.Deterministic(true))
	if err != nil {
		return err
	}
	if err := os.Remove(s.path(readinessFiles, "report.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return errors.Join(
		os.WriteFile(s.path(readinessFiles, "identity.pem"), own, 0o600), //nolint:gosec // both names are fixed
		os.WriteFile(s.path(readinessFiles, "installation.json"), described, 0o600),
	)
}

// described says where the installation answers (contract k18.installation.v1).
func (s *Stand) described() map[string]any {
	var units []map[string]any
	for _, unit := range s.installation.Units {
		addresses := []string{addressOf(unit.Workload)}
		if unit.Instances > 0 {
			for _, place := range unit.Places() {
				addresses = append(addresses, addressOf(place))
			}
		}
		units = append(units, map[string]any{"workload": unit.Workload, "addresses": addresses})
	}
	return map[string]any{
		"installation": Name, "units": units, "database": databaseName + ":5432", "events": eventsName + ":4222",
		"edge": "https://" + outside.PlatformHost,
	}
}
