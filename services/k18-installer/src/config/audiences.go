// What the command line says for the list of who gets tokens for whom.

package config

import (
	"errors"
	"flag"
)

// Audiences is what the list of who gets tokens for whom depends on.
type Audiences struct {
	// Package is the directory with the descriptions of the units and their contracts.
	Package string
	// Document is the path of K02's configuration, which is compared with the list; without one the list is written.
	Document string
}

// usage says what the command does.
func (a *Audiences) usage() string {
	return `mycelvion-installer audiences [options]

Writes for which components each unit gets access tokens, as the configuration of K02 needs it (audiences).
It follows from the package alone, so this command needs no certificate and asks nobody. With the option
-document it compares such a configuration instead, says what is missing in it or too much, and changes nothing.

`
}

// options adds the options, which write what they say into the configuration.
func (a *Audiences) options(flags *flag.FlagSet) {
	flags.StringVar(&a.Package, "package", "",
		"`directory` of the package with the descriptions of the units and their contracts")
	flags.StringVar(&a.Document, "document", "", "`file` with the configuration of K02 (k02.configuration.v1)")
}

// complete checks the options.
func (a *Audiences) complete(arguments []string) error {
	switch {
	case len(arguments) > 0:
		return errors.New("audiences takes only options; the option -help says more")
	case a.Package == "":
		return errors.New("the option -package is missing; it says what the units call")
	}
	return nil
}
