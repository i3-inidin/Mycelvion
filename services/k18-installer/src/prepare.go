// The command that makes what the units need before they start (K18 LLD part 5).

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/events"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/config"
)

// prepare makes what is missing and writes what it has made and found.
func prepare(ctx context.Context, settings config.Preparation, output io.Writer) (int, error) {
	begun := time.Now()
	needed, err := installation.Load(os.DirFS(settings.Package))
	if err != nil {
		return notDone, fmt.Errorf("the descriptions of the units: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, whole)
	defer cancel()
	servers := []target{{"the event transport", settings.Installation.Events}}
	if err := reach(ctx, servers); err != nil {
		return notDone, err
	}
	own, err := enrol(ctx, settings.Access)
	if err != nil {
		return notDone, fmt.Errorf("the program has no certificate: %w", err)
	}
	items, err := events.Prepare(ctx, own, settings.Installation.Events, needed.Events(), settings.Limits)
	occasion := api.Occasion{
		Title: "Preparation of the installation " + settings.Installation.Name, Started: begun,
		Program: version, Package: settings.Package,
	}
	for _, each := range servers {
		occasion.Servers = append(occasion.Servers, each.name+" at "+each.address)
	}
	return say(output, occasion, items, next(err, settings.Enrolment.State))
}

// say writes what was made and found, and returns what that is for another program.
func say(output io.Writer, occasion api.Occasion, items []transport.Item, err error) (int, error) {
	_, written := io.WriteString(output, api.Preparation(occasion, items))
	if err := errors.Join(err, written); err != nil {
		return notDone, err
	}
	// Something different is a failure: nobody knows whether the units can work with it.
	isDifferent := func(item transport.Item) bool { return item.State == transport.Different }
	if slices.ContainsFunc(items, isDifferent) {
		return fail, nil
	}
	return pass, nil
}
