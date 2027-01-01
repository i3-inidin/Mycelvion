// What the command line says for the configuration of the event transport.

package config

import (
	"errors"
	"flag"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/installation"
)

// Transport is what the configuration of the event transport depends on.
type Transport struct {
	Installation installation.Installation
	// Package is the directory with the descriptions of the units and their contracts.
	Package string
	// Output is the file for the configuration.
	Output string
	// Server says where the server finds its files.
	Server transport.Server
}

// usage says what the command does.
func (t *Transport) usage() string {
	return `mycelvion-installer transport [options] <installation>

Writes the configuration of the server of the event transport, with the rights of each unit from its
description. The server needs it before it starts, so this command needs no certificate and asks nobody.
A file that is there stays as it is; the command says whether it is right or what is different.

`
}

// options adds the options, which write what they say into the configuration.
func (t *Transport) options(flags *flag.FlagSet) {
	flags.StringVar(&t.Package, "package", "",
		"`directory` of the package with the descriptions of the units and their contracts")
	flags.StringVar(&t.Output, "output", "", "`file` for the configuration")
	flags.StringVar(&t.Server.Certificate, "certificate", "",
		"`path` at which the server finds its certificate with the name k18-nats (PEM)")
	flags.StringVar(&t.Server.Key, "key", "", "`path` at which the server finds the key of its certificate (PEM)")
	flags.StringVar(&t.Server.Anchor, "anchor", "",
		"`path` at which the server finds the trust anchors of the installation (PEM)")
	flags.StringVar(&t.Server.Store, "store", "", "`path` of the directory in which the server keeps the events")
}

// complete reads the file about the installation and checks the options.
func (t *Transport) complete(arguments []string) error {
	if err := described(&t.Installation, arguments); err != nil {
		return err
	}
	t.Server.Installation, t.Server.Administrator = t.Installation.Name, administrator
	for _, each := range []struct{ value, sentence string }{
		{t.Package, "the option -package is missing; it says what the units need"},
		{t.Output, "the option -output is missing; it names the file for the configuration"},
		{t.Server.Certificate, "the option -certificate is missing; the server has to prove its name"},
		{t.Server.Key, "the option -key is missing; the server needs the key of its certificate"},
		{t.Server.Anchor, "the option -anchor is missing; without it the server cannot check who connects"},
		{t.Server.Store, "the option -store is missing; the server has to know where it keeps the events"},
	} {
		if each.value == "" {
			return errors.New(each.sentence)
		}
	}
	return nil
}
