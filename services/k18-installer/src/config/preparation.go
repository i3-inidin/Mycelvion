// What the command line says for the preparation of an installation.

package config

import (
	"errors"
	"flag"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// administrator is the name in the certificate of the preparation (K22 LLD 3). The event transport lets
// nobody else make streams.
const administrator = "k18-setup"

// Preparation is what the installer needs to know to prepare an installation.
type Preparation struct {
	Access
	// Package is the directory with the descriptions of the units and their contracts.
	Package string
	// Limits are those of every stream.
	Limits transport.Limits
}

// newPreparation returns a preparation with the limits of one server.
func newPreparation() *Preparation {
	return &Preparation{Limits: transport.Defaults()}
}

// usage says what the command does.
func (p *Preparation) usage() string {
	return `mycelvion-installer prepare [options] <installation>

Makes the streams that the units need, where they are missing, and says for each one whether it was made,
is right or is different. It changes and deletes nothing that is there. The certificate has the name
k18-setup.

`
}

// options adds the options, which write what they say into the configuration.
func (p *Preparation) options(flags *flag.FlagSet) {
	p.files(flags)
	flags.StringVar(&p.Package, "package", "",
		"`directory` of the package with the descriptions of the units and their contracts")
	flags.IntVar(&p.Limits.Replicas, "replicas", p.Limits.Replicas,
		"`number` of servers that keep each stream: 1, or 3 in a cluster")
	flags.DurationVar(&p.Limits.Retention, "retention", p.Limits.Retention, "`time` for which events stay")
	flags.Int64Var(&p.Limits.Bytes, "stream-bytes", p.Limits.Bytes,
		"largest `size` of a stream; the oldest events go first")
}

// complete reads the file about the installation and checks the options.
func (p *Preparation) complete(path string) error {
	if err := p.read(path, administrator); err != nil {
		return err
	}
	switch {
	case p.Package == "":
		return errors.New("the option -package is missing; it says what the units need")
	case p.Installation.Events == "":
		return errors.New("the file about the installation does not say where the event transport answers (events)")
	case p.Limits.Replicas != 1 && p.Limits.Replicas != 3:
		return errors.New("a stream is kept by 1 or by 3 servers (-replicas)")
	case p.Limits.Bytes <= 0:
		return errors.New("a stream needs a largest size (-stream-bytes)")
	case p.Limits.Retention < p.Limits.Repeats:
		// The transport cannot recognise a repeated event for longer than it keeps events.
		return errors.New("events stay for at least " + p.Limits.Repeats.String() + " (-retention)")
	}
	return nil
}
