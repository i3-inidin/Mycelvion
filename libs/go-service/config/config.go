// Package config reads the settings of a unit from the environment. Names follow guideline 3:
// MYCELVION_<KNN>_<NAME>. A missing or malformed setting is an error at start; nothing is replaced
// by a guess. Reading goes on after an error, so that one start shows every problem.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Reader reads settings with one prefix.
type Reader struct {
	prefix string
	lookup func(string) (string, bool)
	faults []error
}

// New returns a reader for a component, e.g. k13. The lookup is os.LookupEnv outside of tests.
func New(component string, lookup func(string) (string, bool)) *Reader {
	return &Reader{prefix: "MYCELVION_" + strings.ToUpper(component) + "_", lookup: lookup}
}

// Err returns every problem found so far.
func (r *Reader) Err() error {
	return errors.Join(r.faults...)
}

// fault records a problem with a setting. The value is not part of the text, because it could be a
// secret.
func (r *Reader) fault(name, text string) {
	r.faults = append(r.faults, fmt.Errorf("%s%s %s", r.prefix, name, text))
}

// Text returns a mandatory setting.
func (r *Reader) Text(name string) string {
	value, found := r.lookup(r.prefix + name)
	if !found || value == "" {
		r.fault(name, "is not set")
	}
	return value
}

// Optional returns a setting or its documented default.
func (r *Reader) Optional(name, standard string) string {
	if value, found := r.lookup(r.prefix + name); found {
		return value
	}
	return standard
}

// Choice returns a mandatory setting that must be one of the given values.
func (r *Reader) Choice(name string, allowed ...string) string {
	value := r.Text(name)
	for _, candidate := range allowed {
		if value == candidate {
			return value
		}
	}
	if value != "" {
		r.fault(name, "must be one of "+strings.Join(allowed, ", "))
	}
	return ""
}

// Address returns a mandatory https address without a trailing slash.
func (r *Reader) Address(name string) string {
	value := r.Text(name)
	parsed, err := url.Parse(value)
	if value != "" && (err != nil || parsed.Scheme != "https" || parsed.Host == "") {
		r.fault(name, "is not an https address")
	}
	return strings.TrimSuffix(value, "/")
}

// Endpoint returns a mandatory address of the form host:port, for connections that are not HTTP.
func (r *Reader) Endpoint(name string) string {
	value := r.Text(name)
	host, port, err := net.SplitHostPort(value)
	if value != "" && (err != nil || host == "" || port == "") {
		r.fault(name, "is not of the form host:port")
	}
	return value
}

// Duration returns a setting such as 30s or 5m, or its default, within limits.
func (r *Reader) Duration(name string, standard, lowest, highest time.Duration) time.Duration {
	value, found := r.lookup(r.prefix + name)
	if !found {
		return standard
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed < lowest || parsed > highest {
		r.fault(name, fmt.Sprintf("must be a duration from %s to %s", lowest, highest))
		return standard
	}
	return parsed
}

// Number returns a whole number, or its default, within limits.
func (r *Reader) Number(name string, standard, lowest, highest int) int {
	value, found := r.lookup(r.prefix + name)
	if !found {
		return standard
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < lowest || parsed > highest {
		r.fault(name, fmt.Sprintf("must be a number from %d to %d", lowest, highest))
		return standard
	}
	return parsed
}

// File returns the content of the file a mandatory setting names. Secrets reach a unit only this way.
func (r *Reader) File(name string) []byte {
	path := r.Text(name)
	if path == "" {
		return nil
	}
	content, err := os.ReadFile(path) //nolint:gosec // the path comes from the operator's configuration
	if err != nil {
		r.fault(name, "names a file that cannot be read")
		return nil
	}
	return content
}
