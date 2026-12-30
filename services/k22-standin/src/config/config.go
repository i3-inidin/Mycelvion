// Package config reads the settings of the stand-in and refuses every profile but development.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// Settings of the stand-in.
type Settings struct {
	// Address at which components reach the stand-in; it becomes part of certificates.
	Address string
	// StateDirectory keeps the authority with its key.
	StateDirectory string
	// CredentialDirectory receives the enrolment credentials and the bundle key.
	CredentialDirectory string
	// Places are the credentials the stand-in hands out.
	Places []Place
}

// maxInstances bounds how many credentials one name can have at a time.
const maxInstances = 9

// Place is a directory with a credential for one component. A component with several instances that
// know each other has a place for each of them.
type Place struct {
	Directory, Component string
}

// Read returns the settings. The stand-in keeps the key of the authority in a file, so it starts in
// the profile development only (ADR-0021); in every other profile K22 is Catenarch.
func Read(reader *config.Reader) (Settings, error) {
	reader.Choice("PROFILE", "development")
	settings := Settings{
		Address:             strings.TrimSuffix(reader.Optional("ADDRESS", "https://k22:8443"), "/"),
		StateDirectory:      reader.Text("AUTHORITY_DIR"),
		CredentialDirectory: reader.Text("CREDENTIAL_DIR"),
	}
	places, err := places(reader.Text("COMPONENTS"))
	if err := errors.Join(reader.Err(), err); err != nil {
		return Settings{}, fmt.Errorf("settings of the stand-in: %w", err)
	}
	settings.Places = places
	return settings, nil
}

// places reads a list such as "k13, k14:3": k13 has one place of its name, k14 has k14-1 to k14-3.
func places(list string) ([]Place, error) {
	var all []Place
	for entry := range strings.SplitSeq(list, ",") {
		name, count, several := strings.Cut(strings.TrimSpace(entry), ":")
		if !several {
			if name != "" {
				all = append(all, Place{Directory: name, Component: name})
			}
			continue
		}
		instances, err := strconv.Atoi(count)
		if err != nil || instances < 1 || instances > maxInstances {
			return nil, fmt.Errorf("%q is not a number of instances from 1 to %d", entry, maxInstances)
		}
		for number := range instances {
			all = append(all, Place{Directory: fmt.Sprintf("%s-%d", name, number+1), Component: name})
		}
	}
	return all, nil
}
