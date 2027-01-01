// What every command needs to reach an installation.

package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/authority"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/installation"
)

// Access says where an installation answers and how the program gets its certificate there.
type Access struct {
	Installation installation.Installation
	Enrolment    identity.Enrolment
}

// files adds the options that name the files for the certificate.
func (a *Access) files(flags *flag.FlagSet) {
	flags.Func("bundle-key", "`file` with the key that verifies the trust bundle of the installation (PEM)",
		from(&a.Enrolment.BundleKey, unit.ParseBundleKey))
	flags.Func("credential", "`file` with the credential that K22 takes once for the first certificate",
		from(&a.Enrolment.Credential, trimmed))
	flags.StringVar(&a.Enrolment.State, "state", "",
		"`file` that keeps the certificate with its key, so that the next time needs no new credential")
}

// read reads the file about the installation and checks that the program can get a certificate for this name.
func (a *Access) read(arguments []string, workload string) error {
	if err := described(&a.Installation, arguments); err != nil {
		return err
	}
	k22, found := a.Installation.Unit(authority.Workload)
	switch {
	case !found:
		return errors.New("the installation has no k22, from which the program gets its certificate")
	case a.Enrolment.BundleKey == nil:
		return errors.New("the option -bundle-key is missing; without it K22 cannot prove itself")
	case a.Enrolment.Credential == "" && a.Enrolment.State == "":
		return fmt.Errorf("the program needs a credential for the name %s (-credential), or the certificate that it "+
			"got before (-state)", workload)
	}
	name, err := identity.NewName(a.Installation.Name, workload)
	a.Enrolment.Name, a.Enrolment.Address = name, k22.Addresses[0].String()
	return err
}

// described reads the file about the installation, which is the only argument of a command.
func described(into *installation.Installation, arguments []string) error {
	if len(arguments) != 1 {
		return errors.New("name the file of one installation; the option -help says more")
	}
	return from(into, parse)(arguments[0])
}

// trimmed returns a text without the end of its line.
func trimmed(text []byte) (string, error) {
	return strings.TrimSpace(string(text)), nil
}

// from returns the option that reads a file into a value.
func from[T any](into *T, parse func([]byte) (T, error)) func(string) error {
	return func(path string) error {
		text, err := os.ReadFile(path) //nolint:gosec // the person who starts the program names the file
		if err != nil {
			return fmt.Errorf("read a file: %w", err)
		}
		*into, err = parse(text)
		return err
	}
}
