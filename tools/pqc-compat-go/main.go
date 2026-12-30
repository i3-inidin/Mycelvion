// Command pqc-compat-go is the Go side of the compatibility tests in tools/pqc-compat. It accepts or
// opens one TLS connection the way a component does (guideline 7.4), or signs and verifies with
// ML-DSA-65 over an external μ (K18 LLD 4.2). All input lies in one directory that the test fills.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
)

const usage = "usage: pqc-compat-go serve|dial|sign|verify <directory> [<address>]"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "pqc-compat-go:", err)
		os.Exit(1)
	}
}

// run carries out one task.
func run(arguments []string, output io.Writer) error {
	if len(arguments) < 2 {
		return errors.New(usage)
	}
	directory, err := os.OpenRoot(arguments[1])
	if err != nil {
		return fmt.Errorf("open directory: %w", err)
	}
	defer func() { _ = directory.Close() }()
	switch {
	case arguments[0] == "serve" && len(arguments) == 2:
		return serve(directory, output)
	case arguments[0] == "dial" && len(arguments) == 3:
		return dial(directory, arguments[2], output)
	case arguments[0] == "sign" && len(arguments) == 2:
		return sign(directory)
	case arguments[0] == "verify" && len(arguments) == 2:
		return verify(directory)
	}
	return errors.New(usage)
}
