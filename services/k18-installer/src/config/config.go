// Package config reads the command line and the files it names. The program has no other configuration.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/authority"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

// workload is the name in the certificate of the check (K22 LLD 3).
const workload = "k18-installer"

// command is the only thing that the program can do yet.
const command = "readiness"

const usage = `Checks whether an installation of Mycelvion has everything it needs. It repairs nothing.

  mycelvion-installer readiness [options] <installation>

The installation is a file that says where its units answer (k18.installation.v1). The check gets a
certificate from K22. For that it needs the bundle key of the installation, and a credential for the
name k18-installer or the certificate of an earlier check.

`

// Config is what the command line says.
type Config struct {
	Installation installation.Installation
	// Enrolment is how the check gets its certificate.
	Enrolment identity.Enrolment
	// Confirmed says where the records are of the items that people have confirmed.
	Confirmed map[readiness.ID]string
	// Report is the path of a new file for the document; without one there is only the text.
	Report string
}

// Read reads the command line. When somebody asks for help, it writes the help and returns flag.ErrHelp.
func Read(arguments []string, help io.Writer) (Config, error) {
	named := len(arguments) > 0 && arguments[0] == command
	if named {
		arguments = arguments[1:]
	}
	read := Config{Confirmed: map[readiness.ID]string{}}
	flags := read.options()
	switch err := flags.Parse(arguments); {
	case errors.Is(err, flag.ErrHelp):
		flags.SetOutput(help)
		if _, written := io.WriteString(help, usage); written != nil {
			return Config{}, written
		}
		flags.PrintDefaults()
		return Config{}, err
	case err != nil:
		return Config{}, err
	case !named:
		return Config{}, errors.New("say what to do. There is one command: readiness; the option -help says more")
	case flags.NArg() != 1:
		return Config{}, errors.New("name the file of one installation; the option -help says more")
	}
	err := read.complete(flags.Arg(0))
	return read, err
}

// options returns the options, which write what they say into the configuration.
func (c *Config) options() *flag.FlagSet {
	flags := flag.NewFlagSet("mycelvion-installer", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // the caller says what is wrong
	flags.Func("bundle-key", "`file` with the key that verifies the trust bundle of the installation (PEM)",
		from(&c.Enrolment.BundleKey, unit.ParseBundleKey))
	flags.Func("credential", "`file` with the credential that K22 takes once for the first certificate",
		from(&c.Enrolment.Credential, trimmed))
	flags.StringVar(&c.Enrolment.State, "state", "",
		"`file` that keeps the certificate with its key, so that the next check needs no new credential")
	flags.Func("confirm", "`item=record`: a person confirms an item that no program can see ("+byPeople()+"),\n"+
		"and says where the record is; may be named several times", c.confirm)
	flags.StringVar(&c.Report, "report", "", "new `file` for the report as a document (k18.readiness.v1)")
	return flags
}

// trimmed returns a text without the end of its line.
func trimmed(text []byte) (string, error) {
	return strings.TrimSpace(string(text)), nil
}

// confirm reads what a person has confirmed.
func (c *Config) confirm(text string) error {
	id, record, _ := strings.Cut(text, "=")
	if !slices.Contains(readiness.ByPeople(), readiness.ID(id)) {
		return fmt.Errorf("a person confirms only these items: %s", byPeople())
	}
	if record = strings.TrimSpace(record); record == "" {
		return fmt.Errorf("say where the record for %s is", id)
	}
	c.Confirmed[readiness.ID(id)] = record
	return nil
}

// byPeople names the items that a person confirms.
func byPeople() string {
	items := readiness.ByPeople()
	names := make([]string, len(items))
	for index, each := range items {
		names[index] = string(each)
	}
	return strings.Join(names, ", ")
}

// complete reads the file about the installation and checks that the check can get its certificate.
func (c *Config) complete(path string) error {
	if err := from(&c.Installation, parse)(path); err != nil {
		return err
	}
	k22, found := c.Installation.Unit(authority.Workload)
	switch {
	case !found:
		return errors.New("the installation has no k22, from which the check gets its certificate")
	case c.Enrolment.BundleKey == nil:
		return errors.New("the option -bundle-key is missing; without it K22 cannot prove itself")
	case c.Enrolment.Credential == "" && c.Enrolment.State == "":
		return errors.New("the check needs a credential for its certificate (-credential), or that of an earlier " +
			"check (-state)")
	}
	name, err := identity.NewName(c.Installation.Name, workload)
	c.Enrolment.Name, c.Enrolment.Address = name, k22.Addresses[0].String()
	return err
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
