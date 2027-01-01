// The commands that make what the units need before they start (K18 LLD part 5).

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/events"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/config"
)

// prepare makes what is missing at the servers and writes what it has made and found.
func prepare(ctx context.Context, settings config.Preparation, output io.Writer) (int, error) {
	begun := time.Now()
	needed, err := installation.Load(os.DirFS(settings.Package))
	if err != nil {
		return notDone, fmt.Errorf("the descriptions of the units: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, whole)
	defer cancel()
	servers := []target{
		{"the database server", settings.Installation.Database}, {"the event transport", settings.Installation.Events},
	}
	if err := reach(ctx, servers); err != nil {
		return notDone, err
	}
	own, err := enrol(ctx, settings.Access)
	if err != nil {
		return notDone, fmt.Errorf("the program has no certificate: %w", err)
	}
	items, err := prepareAll(ctx, own, settings, needed)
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
func say(output io.Writer, occasion api.Occasion, items []installation.Item, err error) (int, error) {
	_, written := io.WriteString(output, api.Preparation(occasion, items))
	if err := errors.Join(err, written); err != nil {
		return notDone, err
	}
	// Everything else is a failure: nobody knows whether the units can work with it.
	isBad := func(item installation.Item) bool {
		return item.State != installation.Made && item.State != installation.Right
	}
	if slices.ContainsFunc(items, isBad) {
		return fail, nil
	}
	return pass, nil
}

// databaseServer is the name in the certificate of the database server.
const databaseServer = "k18-database"

// prepareAll prepares the databases and then the event transport. It stops at the first error; the items say
// what was done before it.
func prepareAll(
	ctx context.Context, own *identity.Identity, settings config.Preparation, needed *installation.Installation,
) ([]installation.Item, error) {
	server, err := databases.Connect(ctx, databases.Administrator{
		Address: settings.Installation.Database, User: settings.User, Password: settings.Password,
	}, own.ClientTLS(databaseServer))
	if err != nil {
		return nil, err
	}
	items, err := databases.Prepare(ctx, server, needed.Databases(), settings.Passwords)
	if err == nil {
		var others []installation.Item
		others, err = databases.Unneeded(ctx, server, needed.Databases(), settings.OtherLogins)
		items = append(items, others...)
	}
	if err := errors.Join(err, server.Close(ctx)); err != nil {
		return items, err
	}
	streams, err := events.Prepare(ctx, own, settings.Installation.Events, needed.Events(), settings.Limits)
	return append(items, streams...), err
}
