// Enrolment of a unit at K22 with the files the installer gave it (K22 LLD 4).

package unit

import (
	"context"
	"crypto/mldsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"path/filepath"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// enrolAtAuthority gets the first certificate from K22.
func enrolAtAuthority(ctx context.Context, name identity.Name, settings *config.Reader) (*identity.Identity, error) {
	enrolment := identity.Enrolment{
		Name:       name,
		Address:    settings.Address("K22_ADDRESS"),
		Credential: strings.TrimSpace(string(settings.File("K22_CREDENTIAL_FILE"))),
	}
	if directory := settings.Optional("STATE_DIR", ""); directory != "" {
		enrolment.State = filepath.Join(directory, "identity.pem")
	}
	key, err := ParseBundleKey(settings.File("K22_BUNDLE_KEY_FILE"))
	if err := errors.Join(settings.Err(), err); err != nil {
		return nil, err
	}
	enrolment.BundleKey = key
	return identity.Enrol(ctx, enrolment)
}

// ParseBundleKey reads the PEM file with the key that verifies the trust bundle.
func ParseBundleKey(text []byte) (*mldsa.PublicKey, error) {
	block, _ := pem.Decode(text)
	if block == nil {
		return nil, errors.New("bundle key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, errors.New("bundle key cannot be read")
	}
	key, isMLDSA := parsed.(*mldsa.PublicKey)
	if !isMLDSA || key.Parameters() != mldsa.MLDSA65() {
		return nil, errors.New("bundle key is not an ML-DSA-65 key")
	}
	return key, nil
}
