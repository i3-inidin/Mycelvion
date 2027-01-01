// The command that writes the rights on the event transport (K18 LLD part 5).

package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/events"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/config"
)

// configure writes the configuration of the event transport, with which its server starts.
func configure(settings config.Transport, output io.Writer) (int, error) {
	occasion := api.Occasion{
		Title:   "Rights on the event transport of the installation " + settings.Installation.Name,
		Started: time.Now(), Program: version, Package: settings.Package,
	}
	needed, err := installation.Load(os.DirFS(settings.Package))
	if err != nil {
		return notDone, fmt.Errorf("the descriptions of the units: %w", err)
	}
	item, err := events.Configure(settings.Output, settings.Server, needed.Events())
	if err != nil {
		return notDone, err
	}
	return say(output, occasion, []installation.Item{item}, nil)
}
