// How the stand-in for K02 refuses: in the form of OAuth, with its problem as a further field (K02 LLD 9).

package trusttest

import (
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// OAuth gives an error of K02 the form of RFC 6749, 5.2, as K02 does for its operations token and
// pushAuthorization. Tests that play K02 themselves need it. K01 and the others get a problem without this form
// only for errors inside K02, and when the caller may not call the operation at all.
func OAuth(failure *problem.Problem) *server.Answer {
	switch {
	case failure.HasReason("forbidden.edge"):
		return nil
	case failure.HasReason("forbidden.identity"):
		return inOAuth(http.StatusUnauthorized, "invalid_client", failure)
	case failure.Class == problem.Forbidden:
		return inOAuth(http.StatusBadRequest, "invalid_grant", failure)
	case failure.Class == problem.Invalid:
		return inOAuth(http.StatusBadRequest, "invalid_request", failure)
	case failure.Class == problem.Halted, failure.Class == problem.Unavailable:
		return inOAuth(http.StatusServiceUnavailable, unavailable, failure)
	}
	return nil
}

// inOAuth returns an error of OAuth with the problem behind it.
func inOAuth(status int, word string, failure *problem.Problem) *server.Answer {
	return server.JSON(status, map[string]any{"error": word, "problem": failure})
}

// refuse returns an error of OAuth with the problem that K02 has in such a case.
func refuse(status int, word string) *server.Answer {
	code := "forbidden.denied"
	switch {
	case status == http.StatusUnauthorized:
		code = "forbidden.identity"
	case word == "invalid_request":
		code = "invalid.request"
	case status == http.StatusServiceUnavailable:
		failure := problem.Shared("k02").New("halted.evidence", problem.WithProvider("k13"))
		return inOAuth(status, word, failure)
	}
	return inOAuth(status, word, problem.Shared("k02").New(code))
}

// WrongConnection returns the problem of K02 for a sign-in over a connection that it does not have
// (k02.errors.v1).
func WrongConnection() *problem.Problem {
	failure := problem.Shared("k02").New("invalid.request")
	failure.Code = "k02.invalid.connection"
	return failure
}
