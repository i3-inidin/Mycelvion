// Package config reads the command line and the files it names. The program has no other configuration.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

const about = `Prepares an installation of Mycelvion for its units, and checks whether it has everything it needs.

The installation is a file that says where it answers (k18.installation.v1). Only audiences needs none.
The commands prepare and readiness get a certificate from K22. For that they need the bundle key of the
installation, and a credential for the name of the command or the certificate that it got before.

`

// Command is what the command line asks for: exactly one of these.
type Command struct {
	Readiness   *Readiness
	Preparation *Preparation
	Transport   *Transport
	Audiences   *Audiences
}

// command is one thing that the program can do.
type command interface {
	usage() string
	options(flags *flag.FlagSet)
	// complete checks the options and the arguments after them, and reads the files that they name.
	complete(arguments []string) error
}

// Read reads the command line. When somebody asks for help, it writes the help and returns flag.ErrHelp.
func Read(arguments []string, help io.Writer) (Command, error) {
	check, prepare := &Readiness{Confirmed: map[readiness.ID]string{}}, newPreparation()
	carrier, tokens, name := &Transport{}, &Audiences{}, ""
	if len(arguments) > 0 {
		name, arguments = arguments[0], arguments[1:]
	}
	switch name {
	case "readiness":
		return Command{Readiness: check}, read(check, arguments, help)
	case "prepare":
		return Command{Preparation: prepare}, read(prepare, arguments, help)
	case "transport":
		return Command{Transport: carrier}, read(carrier, arguments, help)
	case "audiences":
		return Command{Audiences: tokens}, read(tokens, arguments, help)
	case "-help", "--help", "-h":
		return Command{}, describe(help, tokens, carrier, prepare, check)
	default:
		return Command{}, errors.New("say what to do. The commands are audiences, transport, prepare and readiness; " +
			"the option -help says more")
	}
}

// read reads the options and the arguments of a command.
func read(asked command, arguments []string, help io.Writer) error {
	flags := flagsOf(asked)
	switch err := flags.Parse(arguments); {
	case errors.Is(err, flag.ErrHelp):
		return describe(help, asked)
	case err != nil:
		return err
	}
	return asked.complete(flags.Args())
}

// flagsOf returns the options of a command.
func flagsOf(asked command) *flag.FlagSet {
	flags := flag.NewFlagSet("mycelvion-installer", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // the caller says what is wrong
	asked.options(flags)
	return flags
}

// describe writes what commands do and returns flag.ErrHelp.
func describe(help io.Writer, commands ...command) error {
	if _, err := io.WriteString(help, about); err != nil {
		return err
	}
	for _, each := range commands {
		if _, err := fmt.Fprint(help, each.usage()); err != nil {
			return err
		}
		flags := flagsOf(each)
		flags.SetOutput(help)
		flags.PrintDefaults()
		if _, err := fmt.Fprintln(help); err != nil {
			return err
		}
	}
	return flag.ErrHelp
}
