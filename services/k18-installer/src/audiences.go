// The command that says who gets tokens for whom (K18 LLD part 5).

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/adapters/tokens"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/config"
)

// list writes for whom each unit gets tokens, or compares the configuration of K02 with it.
func list(settings config.Audiences, output io.Writer) (int, error) {
	occasion := api.Occasion{
		Title:   "Tokens in the configuration of K02, " + settings.Document,
		Started: time.Now(), Program: version, Package: settings.Package,
	}
	units, err := installation.Load(os.DirFS(settings.Package))
	if err != nil {
		return notDone, fmt.Errorf("the descriptions of the units: %w", err)
	}
	needed := units.Audiences()
	if len(needed) == 0 {
		return notDone, errors.New("no unit in the package needs a token, so these are not the units of a release")
	}
	if settings.Document != "" {
		items, err := tokens.Compare(settings.Document, units)
		if err != nil {
			return notDone, err
		}
		return say(output, occasion, items, nil)
	}
	text, err := api.Audiences(needed)
	if err != nil {
		return notDone, err
	}
	if _, err := io.WriteString(output, text); err != nil {
		return notDone, err
	}
	return pass, nil
}
