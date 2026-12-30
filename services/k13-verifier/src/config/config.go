// Package config reads the command line and the files it names. The program has no other configuration.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/verification"
)

const usage = `Checks an audit package of Mycelvion without access to the installation that made it.

  k13-verifier [options] <package>

The package is the ZIP archive, or the file package.jsonl from it. Each option names a file with
something you know from another source than the package. Without them the check is not complete.

`

// Config is what the command line says.
type Config struct {
	// Package is the path of the package.
	Package string
	Trust   verification.Trust
}

// Read reads the command line. When somebody asks for help, it writes the help and returns flag.ErrHelp.
func Read(arguments []string, help io.Writer) (Config, error) {
	read := Config{Trust: verification.Trust{Checkpoints: map[string][]byte{}}}
	flags := flag.NewFlagSet("k13-verifier", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // the caller says what is wrong
	flags.Func("keys", "`file` with the public keys of the installation for checkpoints (JSON Web Key Set)",
		from(&read.Trust.Keys, verification.ParseKeys))
	flags.Func("authorities", "`file` with the certificates (PEM) that count for time stamps, from the EU trusted list",
		from(&read.Trust.Authorities, timestamp.ParseAuthorities))
	flags.Func("checkpoint", "`file` with a signed checkpoint the package has to lead to; may be named several times",
		func(path string) error {
			text, err := content(path)
			read.Trust.Checkpoints[path] = text
			return err
		})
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
	case flags.NArg() != 1:
		return Config{}, errors.New("name one package; the option -help says more")
	}
	read.Package = flags.Arg(0)
	return read, nil
}

// from returns the option that reads a file into a value.
func from[T any](into *T, parse func([]byte) (T, error)) func(string) error {
	return func(path string) error {
		text, err := content(path)
		if err != nil {
			return err
		}
		*into, err = parse(text)
		return err
	}
}

// content returns what stands in a file.
func content(path string) ([]byte, error) {
	text, err := os.ReadFile(path) //nolint:gosec // the person who starts the program names the file
	if err != nil {
		return nil, fmt.Errorf("read a file: %w", err)
	}
	return text, nil
}
