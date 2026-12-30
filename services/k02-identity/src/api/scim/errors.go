// Errors as RFC 7644, 3.12 wants them.

package scim

import (
	"cmp"
	"errors"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const errorSchema = "urn:ietf:params:scim:api:messages:2.0:Error"

// The kinds of errors that the RFC calls scimType.
const (
	invalidFilter = "invalidFilter"
	invalidPath   = "invalidPath"
	invalidSyntax = "invalidSyntax"
	invalidValue  = "invalidValue"
	mutability    = "mutability"
	noTarget      = "noTarget"
	uniqueness    = "uniqueness"
)

// Fault says why K02 does not take a request. The detail names an attribute and never its value; an
// administrator of the IDM reads it there.
type Fault struct{ Kind, Detail string }

// Error implements error.
func (f *Fault) Error() string {
	return f.Kind + ": " + f.Detail
}

// refused makes a problem of the reason for which this package or the directory refuses a request.
// Other errors stay as they are.
func refused(err error) error {
	var fault *Fault
	switch {
	case errors.As(err, &fault):
		return api.Catalogue.New("invalid.request", problem.WithDetail(fault.Detail), problem.WithCause(fault))
	case errors.Is(err, directory.ErrUnusable):
		return refused(&Fault{invalidValue, err.Error()})
	case errors.Is(err, directory.ErrUnknown):
		return api.Catalogue.New("invalid.not_found", problem.WithCause(err))
	case errors.Is(err, directory.ErrKnown):
		return api.Catalogue.New("conflict.known_already", problem.WithCause(err))
	case errors.Is(err, directory.ErrMeanwhile):
		return api.Catalogue.New("conflict.changed_meanwhile", problem.WithCause(err))
	}
	return err
}

// inOwnForm gives an error the form of the RFC. An error inside K02 has none and stays a problem, and
// so does an operation that is not built.
func inOwnForm(failure *problem.Problem) *server.Answer {
	status, body := failure.Status, map[string]any{"schemas": []string{errorSchema}, "detail": failure.Title}
	var fault *Fault
	switch {
	case errors.As(failure, &fault):
		body["scimType"], body["detail"] = fault.Kind, fault.Detail
	case status == http.StatusBadRequest:
		body["scimType"], body["detail"] = invalidSyntax, cmp.Or(failure.Detail, failure.Title)
	case failure.HasReason("conflict.known_already"):
		body["scimType"] = uniqueness
	case failure.Class == problem.Forbidden:
		status = http.StatusUnauthorized
	case status != http.StatusNotFound && status != http.StatusConflict && status != http.StatusServiceUnavailable:
		return nil
	}
	body["status"] = strconv.Itoa(status)
	made := answer(status, body)
	if status == http.StatusUnauthorized {
		made.WithHeader("WWW-Authenticate", "Bearer")
	}
	return made
}
