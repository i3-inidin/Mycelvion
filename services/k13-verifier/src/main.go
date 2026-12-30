// Command k13-verifier checks an audit package of the evidence chain (K13 LLD 5.3). It runs outside of an
// installation and asks nobody: it knows what is in the package and in the files that the reader names.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/adapters/archive"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/api"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/config"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/contracts"
	"github.com/i3-inidin/Mycelvion/services/k13-verifier/src/domain/verification"
)

// What the program returns, for whoever starts it from another program. Only the first one means that the
// package may be relied on.
const (
	valid = iota
	notValid
	notStarted
	incomplete
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run checks the package that the arguments name, writes the report and returns the result as a number.
func run(arguments []string, output, problems io.Writer) int {
	result, err := check(arguments, output)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return valid
	case err != nil:
		_, _ = fmt.Fprintf(problems, "k13-verifier: %v\n", err) // there is nobody left to tell
		return notStarted
	case result == verification.Valid:
		return valid
	case result == verification.Incomplete:
		return incomplete
	default:
		return notValid
	}
}

// check checks a package and writes the report.
func check(arguments []string, output io.Writer) (verification.Result, error) {
	settings, err := config.Read(arguments, output)
	if err != nil {
		return verification.NotValid, err
	}
	known, err := contracts.Load()
	if err != nil {
		return verification.NotValid, err
	}
	opened, err := archive.Open(settings.Package, known)
	if err != nil {
		return verification.NotValid, err
	}
	report := verification.Verify(opened, known, settings.Trust)
	if err := opened.Close(); err != nil {
		return verification.NotValid, fmt.Errorf("close the package: %w", err)
	}
	if _, err := fmt.Fprintf(output, "%s\nChecked with the event types %s of this program.\n",
		api.Text(report), known.Version); err != nil {
		return verification.NotValid, fmt.Errorf("write the report: %w", err)
	}
	return report.Result(), nil
}
