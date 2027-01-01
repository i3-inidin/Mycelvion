// Package containers runs the installation in containers on one machine: a stand-in of K22, the
// database, the event transport and every unit of the repository, from their images. It is made for
// CI; it needs Docker and nothing else, and says nothing about the runtime of a real installation.
package containers

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// Name is the name of the installation in every certificate.
const Name = "test"

// formation is how long after the start of the stand instances that know each other may begin without data.
const formation = time.Hour

// Names in the certificates of the containers that have a special part.
const (
	// Authority is the workload that issues all certificates.
	Authority    = "k22"
	databaseName = "k18-database"
	eventsName   = "k18-nats"
	// administrator prepares databases and streams; the stand itself plays it.
	administrator = "k18-setup"
)

// Stand is an installation on this machine.
type Stand struct {
	installation *installation.Installation
	directory    string
	tag          string
	user         string
	callers      []string
	// audiences is who gets tokens for whom.
	audiences []installation.Audience
	// formed is until when instances that know each other may begin without data, as the operator says it at the
	// first start (K14 LLD 3.8).
	formed string

	mu     sync.Mutex
	acting map[string]*identity.Identity
}

// New returns the stand for the units of the repository. The directory receives everything the stand
// writes; the tag is the one of the images. Callers are workloads without a unit, as which the
// checks make calls.
func New(units *installation.Installation, directory, tag string, callers []string) *Stand {
	return &Stand{
		installation: units, directory: directory, tag: tag, callers: callers,
		audiences: audiences(units, callers), user: fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		formed: time.Now().Add(formation).UTC().Format(time.RFC3339),
		acting: map[string]*identity.Identity{},
	}
}

// names returns everything that has an address or a certificate, in a fixed order.
func (s *Stand) names() []string {
	names := append([]string{
		databaseName, eventsName, administrator, checker, outside.CustomerName, supplierName,
	}, s.callers...)
	for _, each := range s.installation.Units {
		names = append(names, each.Places()...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// components says for whom K22 makes credentials, in the form its stand-in reads. A unit whose
// instances know each other gets one for each of them.
func (s *Stand) components() string {
	names := append([]string{databaseName, eventsName, administrator, checker}, s.callers...)
	several := map[string]int{}
	for _, each := range s.installation.Units {
		names = append(names, each.Workload)
		several[each.Workload] = each.Instances
	}
	slices.Sort(names)
	var entries []string
	for _, name := range slices.Compact(names) {
		switch {
		case name == Authority:
		case several[name] > 0:
			entries = append(entries, fmt.Sprintf("%s:%d", name, several[name]))
		default:
			entries = append(entries, name)
		}
	}
	return strings.Join(entries, ",")
}

// place returns the name of the container that answers for a workload, the first of several.
func (s *Stand) place(workload string) string {
	for _, each := range s.installation.Units {
		if each.Workload == workload {
			return each.Places()[0]
		}
	}
	return workload
}

// path returns a place in the directory of the stand.
func (s *Stand) path(parts ...string) string {
	return filepath.Join(append([]string{s.directory}, parts...)...)
}

// Give puts a file into a directory that a unit keeps, named by its setting, as an operator does with the
// files of a source. The name has slashes.
func (s *Stand) Give(workload, setting, name string, content []byte) error {
	file, err := s.given(workload, setting, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return os.WriteFile(file, content, 0o600)
}

// Take removes a file that the unit was given.
func (s *Stand) Take(workload, setting, name string) error {
	file, err := s.given(workload, setting, name)
	if err != nil {
		return err
	}
	return os.Remove(file)
}

// given returns the place of a file in a directory that a unit keeps.
func (s *Stand) given(workload, setting, name string) (string, error) {
	for _, unit := range s.installation.Units {
		for _, each := range unit.Volumes {
			if unit.Workload == workload && each.Setting == setting {
				return s.path(kept(unit.Places()[0], each), filepath.FromSlash(name)), nil
			}
		}
	}
	return "", fmt.Errorf("%s has no directory %s", workload, setting)
}

// Address returns the address at which this machine reaches a unit.
func (s *Stand) Address(workload string) string {
	return "https://" + s.host(s.place(workload)) + ":" + port
}

// Outbound returns where the companion of a program would take calls if it did so for everyone. In the
// network of the units nothing may answer there.
func (s *Stand) Outbound(program string) string {
	return s.host(program) + ":" + outboundPort
}

// Lent returns where the companion of a program would give its database if it did so for everyone. In the
// network of the units nothing may answer there either.
func (s *Stand) Lent(program string) string {
	return s.host(program) + ":" + databasePort
}

// Identity lets the stand act as a workload. For a running unit it uses a copy of the certificate the
// unit keeps, for every other name the credential K22 gave out.
func (s *Stand) Identity(ctx context.Context, workload string) (*identity.Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if own := s.acting[workload]; own != nil {
		return own, nil
	}
	state := s.path("acting", workload+".pem")
	isIt := func(each installation.Unit) bool { return each.Workload == workload }
	if _, err := os.Stat(state); err != nil && slices.ContainsFunc(s.installation.Units, isIt) {
		kept, err := os.ReadFile(s.path("identity", s.place(workload), "identity.pem"))
		if err != nil {
			return nil, fmt.Errorf("%s has no certificate yet: %w", workload, err)
		}
		if err := os.WriteFile(state, kept, 0o600); err != nil { //nolint:gosec // a workload has no path in its name
			return nil, err
		}
	}
	own, err := s.enrol(ctx, workload, state)
	if err != nil {
		return nil, err
	}
	s.acting[workload] = own
	return own, nil
}

// enrol gets a certificate for a workload and keeps it in a file, or goes on with the kept one.
func (s *Stand) enrol(ctx context.Context, workload, state string) (*identity.Identity, error) {
	name, err := identity.NewName(Name, workload)
	if err != nil {
		return nil, err
	}
	credential, credentialErr := os.ReadFile(s.path("enrolment", s.place(workload), "credential"))
	text, keyErr := os.ReadFile(s.path("enrolment", s.place(workload), "bundle-key.pem"))
	if err := errors.Join(credentialErr, keyErr); err != nil {
		return nil, fmt.Errorf("K22 gave nothing to %s: %w", workload, err)
	}
	key, err := unit.ParseBundleKey(text)
	if err != nil {
		return nil, err
	}
	own, err := identity.Enrol(ctx, identity.Enrolment{
		Name: name, Address: s.Address(Authority), Credential: strings.TrimSpace(string(credential)),
		BundleKey: key, State: state,
	})
	if err != nil {
		return nil, fmt.Errorf("certificate of %s: %w", workload, err)
	}
	return own, nil
}

// compose runs Docker Compose with the file of the stand.
func (s *Stand) compose(ctx context.Context, arguments ...string) error {
	given := append([]string{"compose", "--progress", "plain", "--file", s.path("compose.json")}, arguments...)
	command := exec.CommandContext(ctx, "docker", given...) //nolint:gosec // only our own arguments
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("docker compose %s: %w", arguments[0], err)
	}
	return nil
}

// Report prints the state of all containers, which of them were started again, how much memory they use, and
// why a unit is not ready.
func (s *Stand) Report(ctx context.Context) error {
	return errors.Join(
		s.compose(ctx, "ps", "--all"),
		s.reportRestarts(ctx),
		s.compose(ctx, "stats", "--no-stream", "--format", "table {{.Name}}\t{{.MemUsage}}"),
		s.compose(ctx, "logs", "--no-color", "--tail", "15"),
	)
}

// Stop ends the installation and deletes everything it has stored.
func (s *Stand) Stop(ctx context.Context) error {
	return errors.Join(s.compose(ctx, "down", "--volumes", "--timeout", "10"), os.RemoveAll(s.directory))
}
