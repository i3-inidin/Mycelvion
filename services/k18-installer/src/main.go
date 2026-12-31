// Command mycelvion-installer checks whether an installation has everything it needs (K18 LLD 5.5). A person
// starts it. It repairs nothing, and it asks the units over their contracts.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/authority"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/units"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/config"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

// What the program returns, for whoever starts it from another program. Only the first one means that the
// installation has everything.
const (
	pass = iota
	fail
	notDone
	unknown
)

const (
	// enrolment is how long K22 has to give the check its certificate.
	enrolment = time.Minute
	// whole is how long all looks together may take.
	whole = 5 * time.Minute
)

// purpose is the one that the check names in all its calls.
const purpose = "system.component-state"

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// run carries out what the arguments ask for and returns the result as a number.
func run(ctx context.Context, arguments []string, output, problems io.Writer) int {
	result, err := answer(ctx, arguments, output)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return pass
	case err != nil:
		_, _ = fmt.Fprintf(problems, "mycelvion-installer: %v\n", err) // there is nobody left to tell
		return notDone
	case result == readiness.Pass:
		return pass
	case result == readiness.Fail:
		return fail
	default:
		return unknown
	}
}

// answer checks an installation and writes the report.
func answer(ctx context.Context, arguments []string, output io.Writer) (readiness.Result, error) {
	settings, err := config.Read(arguments, output)
	if err != nil {
		return readiness.Unknown, err
	}
	kept, err := create(settings.Report)
	if err != nil {
		return readiness.Unknown, err
	}
	report, err := check(ctx, settings)
	if err != nil {
		return readiness.Unknown, errors.Join(err, kept.discard())
	}
	document, err := api.Document(report)
	if err != nil {
		return readiness.Unknown, errors.Join(err, kept.discard())
	}
	_, err = io.WriteString(output, api.Text(report))
	return report.Result(), errors.Join(err, kept.write(document))
}

// check looks at an installation.
func check(ctx context.Context, settings config.Config) (readiness.Report, error) {
	report := readiness.Report{
		Installation: settings.Installation.Name, Run: wire.NewID(), Program: version, Started: time.Now(),
	}
	looks, err := choose(ctx, settings)
	if err != nil {
		return report, err
	}
	call := callctx.NewCall(purpose)
	call.Run = report.Run
	ctx, end := callctx.With(ctx, call)
	defer end()
	ctx, cancel := context.WithTimeout(ctx, whole)
	defer cancel()
	report.Items = readiness.Check(ctx, looks...)
	report.Completed = time.Now()
	return report, nil
}

// choose returns what the check looks at. Without a certificate there is little left.
func choose(ctx context.Context, settings config.Config) ([]readiness.Look, error) {
	looks := []readiness.Look{readiness.Known(readiness.Confirmed(settings.Confirmed))}
	ctx, cancel := context.WithTimeout(ctx, enrolment)
	defer cancel()
	own, err := identity.Enrol(ctx, settings.Enrolment)
	if err == nil {
		return append(looks, units.Look(own, settings.Installation.Units)), nil
	}
	faults, known := authority.Explain(err)
	if !known {
		return nil, fmt.Errorf("the check has no certificate: %w", err)
	}
	return append(looks, readiness.Known(faults)), nil
}
