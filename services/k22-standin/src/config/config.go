// Package config reads the settings of the stand-in and refuses every profile but development.
package config

import (
	"fmt"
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
	// Components are the names that get a credential.
	Components []string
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
	for name := range strings.SplitSeq(reader.Text("COMPONENTS"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			settings.Components = append(settings.Components, name)
		}
	}
	if err := reader.Err(); err != nil {
		return Settings{}, fmt.Errorf("settings of the stand-in: %w", err)
	}
	return settings, nil
}
