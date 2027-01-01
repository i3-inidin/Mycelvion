// Command stand runs the whole platform from the images of its units on one machine and checks how
// they work together (ADR-0043). It is made for CI: it needs Docker and nothing else.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/checks"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// usage says how the command is called.
const usage = `stand [flags] edges          shows who calls and follows whom, from the descriptions of the units
stand [flags] start          starts all units from their images
stand [flags] check closed   checks that nothing works without the trust kernel
stand [flags] check path     checks the way of two people through the trust kernel
stand [flags] check readiness  checks that the readiness check finds every unit ready
stand [flags] check web      checks that somebody can use the web application
stand [flags] check wiring   checks that every component reaches every operation it may call
stand [flags] check keys     checks that every component can use its keys, and nobody else
stand [flags] check speed    measures how long a decision and an entry take
stand [flags] check outages  checks what happens while a part of the platform is away
stand [flags] check halts    measures how long a halt takes to stop every unit
stand [flags] check revocations  measures how long somebody goes on who has lost the platform
stand [flags] check locked   checks that the evidence chain goes on after a halt of its key for checkpoints
stand [flags] check restore  puts a backup back, with and without a loss, and looks at what is left
stand [flags] report         shows the state and the last messages of all containers
stand [flags] stop           ends all units and deletes what they stored

Inside the containers of the stand, with the directory of their files:

stand [flags] customer       answers as the customer's identity provider, before Keycloak
stand [flags] supplier       answers as the time-stamping authority, the ERP system and the provider of models
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run carries out one command.
func run(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("stand", flag.ContinueOnError)
	repository := flags.String("repository", ".", "root of the repository")
	directory := flags.String("directory", filepath.Join(os.TempDir(), "stand"), "where the stand keeps its files")
	tag := flags.String("tag", "", "tag of the images")
	flags.Usage = func() {
		_, _ = fmt.Fprint(flags.Output(), usage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	place, err := filepath.Abs(*directory)
	if err != nil {
		return err
	}
	switch flags.Arg(0) {
	case outside.CustomerName:
		return outside.Customer(ctx, place)
	case "supplier":
		return outside.Supplier(ctx, place)
	}
	units, err := installation.Load(os.DirFS(*repository))
	if err == nil {
		err = units.Configure(os.DirFS(*repository))
	}
	if err != nil {
		return fmt.Errorf("the descriptions of the units do not fit: %w", err)
	}
	stand := containers.New(units, place, *tag, append(checks.Names(), checks.Former, containers.Entrance))
	switch command := flags.Arg(0); command {
	case "edges":
		fmt.Print(units.Edges())
		return nil
	case "start":
		if *tag == "" {
			return errors.New("start needs the tag of the images")
		}
		return stand.Start(ctx)
	case "check":
		if err := stand.Usable(); err != nil {
			return err
		}
		return check(ctx, flags.Arg(1), stand, units)
	case "report":
		return stand.Report(ctx)
	case "stop":
		return stand.Stop(ctx)
	default:
		flags.Usage()
		return fmt.Errorf("unknown command %q", command)
	}
}

// check runs one check. If it fails, it also shows what the containers say about that.
func check(
	ctx context.Context, name string, stand *containers.Stand, units *installation.Installation,
) error {
	began := time.Now()
	err := checked(ctx, name, stand, units)
	if err == nil {
		return nil
	}
	return errors.Join(err, stand.Explain(ctx, began, checks.Failed(err)))
}

// checked runs the check of a name.
func checked(
	ctx context.Context, name string, stand *containers.Stand, units *installation.Installation,
) error {
	switch name {
	case "closed":
		return checks.Closed(ctx, stand, units)
	case "path":
		return checks.Path(ctx, stand, units)
	case "readiness":
		return checks.Readiness(ctx, stand)
	case "web":
		return checks.Application(ctx, stand, units)
	case "wiring":
		return checks.Wired(ctx, stand, units)
	case "keys":
		return checks.Keys(ctx, stand, units)
	case "speed":
		return checks.Speed(ctx, stand, units)
	case "halts":
		return checks.Halts(ctx, stand, units)
	case "outages":
		return checks.Outages(ctx, stand, units)
	case "locked":
		return checks.Locked(ctx, stand, units)
	case "revocations":
		return checks.Revocations(ctx, stand, units)
	case "restore":
		return checks.Restore(ctx, stand, units)
	default:
		return fmt.Errorf("unknown check %q", name)
	}
}
