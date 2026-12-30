// Package config reads the settings of the unit: where it may go, and whom it trusts there.
package config

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// hostForm is a host name or an address, with a port if that is not 443. Every host is named as a
// whole; there are no patterns.
var hostForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?(:[0-9]{1,5})?$`)

// Settings are the hosts to which calls may go.
type Settings struct {
	// Hosts are written in lower case, with a port only if that is not 443.
	Hosts []string
	// Anchors are the authorities whose certificates count for these hosts. The pool is never nil,
	// because then those of the operating system would count.
	Anchors *x509.CertPool
}

// Read returns the settings. Without a host no provider outside can be called.
func Read(reader *config.Reader) (Settings, error) {
	settings := Settings{Anchors: x509.NewCertPool()}
	list := reader.Optional("PROVIDER_HOSTS", "")
	if list == "" {
		return settings, nil
	}
	for entry := range strings.SplitSeq(list, ",") {
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(entry)), ":443")
		if !hostForm.MatchString(host) {
			return settings, fmt.Errorf("MYCELVION_K10_PROVIDER_HOSTS: %.80q is not a host", entry)
		}
		settings.Hosts = append(settings.Hosts, host)
	}
	text := reader.File("PROVIDER_ANCHORS_FILE")
	if text == nil {
		// The reader has recorded what is missing, and ends the start.
		return settings, nil
	}
	if err := addAnchors(settings.Anchors, text); err != nil {
		return settings, fmt.Errorf("MYCELVION_K10_PROVIDER_ANCHORS_FILE: %w", err)
	}
	return settings, nil
}

// addAnchors reads certificates in PEM form. Anything else in the file is a mistake, not something to
// pass over: the operator would look for the fault at the provider.
func addAnchors(pool *x509.CertPool, text []byte) error {
	rest := bytes.TrimSpace(text)
	if len(rest) == 0 {
		return errors.New("the file is empty")
	}
	for len(rest) > 0 {
		block, next := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" {
			return errors.New("the file has something that is not a certificate in PEM form")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("read a certificate: %w", err)
		}
		if !certificate.IsCA {
			return fmt.Errorf("the certificate of %.80q is not that of an authority", certificate.Subject.CommonName)
		}
		pool.AddCert(certificate)
		rest = bytes.TrimSpace(next)
	}
	return nil
}
