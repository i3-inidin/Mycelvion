// Package config reads what the operator has decided for this unit: the configuration of K10 in the
// installation, one document (contract k10.configuration.v1).
package config

import (
	"bytes"
	"crypto/x509"
	_ "embed"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

//go:embed generated/k10.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Read returns the hosts of providers to which calls may go, each with the authorities whose
// certificates count there. A host has a port only if that is not 443. Without a host no provider
// outside can be called.
func Read(settings *config.Reader) (map[string]*x509.CertPool, error) {
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return nil, err
	}
	hosts, err := parse(text)
	if err != nil {
		return nil, fmt.Errorf("configuration: %w", err)
	}
	return hosts, nil
}

// parse checks a configuration against the contract and what a schema cannot say.
func parse(text []byte) (map[string]*x509.CertPool, error) {
	if err := document.CheckDocument(text); err != nil {
		return nil, err
	}
	var read struct {
		Providers []struct {
			Host        string `json:"host"`
			TrustAnchor string `json:"trust_anchor"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	hosts := map[string]*x509.CertPool{}
	for _, each := range read.Providers {
		host := strings.TrimSuffix(each.Host, ":443")
		if hosts[host] != nil {
			return nil, fmt.Errorf("the host %s is there twice", host)
		}
		anchors, err := anchorsOf([]byte(each.TrustAnchor))
		if err != nil {
			return nil, fmt.Errorf("trust anchor of %s: %w", host, err)
		}
		hosts[host] = anchors
	}
	return hosts, nil
}

// anchorsOf reads certificates in PEM form. Anything else is a mistake, not something to pass over: the
// operator would look for the fault at the provider.
func anchorsOf(text []byte) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	for rest := bytes.TrimSpace(text); len(rest) > 0; {
		block, next := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" {
			return nil, errors.New("there is something that is not a certificate in PEM form")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("read a certificate: %w", err)
		}
		if !certificate.IsCA {
			name := certificate.Subject.CommonName
			return nil, fmt.Errorf("the certificate of %.80q is not that of an authority", name)
		}
		pool.AddCert(certificate)
		rest = bytes.TrimSpace(next)
	}
	return pool, nil
}
