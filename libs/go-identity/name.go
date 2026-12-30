// Component names: spiffe://<installation>/<component> (K22 LLD 3).

package identity

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ErrName is wrapped by every error about a certificate or text without a valid component name.
var ErrName = errors.New("not a component name")

var (
	installationPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,61}[a-z0-9])?$`)
	componentPattern    = regexp.MustCompile(`^k(0[1-9]|1[0-9]|2[0-2])(-[a-z0-9]+)*$`)
)

// Name says which component of which installation a peer is.
type Name struct {
	Installation string
	// Component is a workload name, e.g. k13 or k09-connector-graph.
	Component string
}

// NewName checks both parts of a name.
func NewName(installation, component string) (Name, error) {
	if !installationPattern.MatchString(installation) || !componentPattern.MatchString(component) {
		return Name{}, fmt.Errorf("installation %.80q, component %.80q: %w", installation, component, ErrName)
	}
	return Name{Installation: installation, Component: component}, nil
}

// ParseName reads the URI form of a name.
func ParseName(uri *url.URL) (Name, error) {
	plain := uri.Scheme == "spiffe" && uri.User == nil && uri.RawQuery == "" && uri.Fragment == ""
	component, rooted := strings.CutPrefix(uri.Path, "/")
	if !plain || !rooted {
		return Name{}, fmt.Errorf("URI %.200q: %w", uri.String(), ErrName)
	}
	return NewName(uri.Host, component)
}

// NameOf returns the name in a certificate. The profile mycelvion-component allows exactly one URI
// name and an empty subject, so a certificate with more is not a component certificate.
func NameOf(certificate *x509.Certificate) (Name, error) {
	if len(certificate.URIs) != 1 || len(certificate.EmailAddresses) > 0 ||
		len(certificate.IPAddresses) > 0 || certificate.Subject.String() != "" {
		return Name{}, fmt.Errorf("certificate with other names: %w", ErrName)
	}
	return ParseName(certificate.URIs[0])
}

// URI returns the form that certificates carry.
func (n Name) URI() *url.URL {
	return &url.URL{Scheme: "spiffe", Host: n.Installation, Path: "/" + n.Component}
}

// String returns the URI form.
func (n Name) String() string {
	return n.URI().String()
}

// Number returns the component number of a workload, e.g. k09 for k09-connector-graph.
func (n Name) Number() string {
	number, _, _ := strings.Cut(n.Component, "-")
	return number
}
