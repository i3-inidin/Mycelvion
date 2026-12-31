// The form of errors for callers from outside (K01 LLD part 4, 4). They learn the class of an error and
// what they can do, never the reason of a denial and never which component has failed.

package door

import (
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// Problem returns a problem without its origin and its hops. Only a caller whose request is wrong, or
// does not fit how things are, learns what is in the way.
func Problem(failure *problem.Problem) *server.Answer {
	left := problem.Problem{
		Type: failure.Type, Title: failure.Title, Status: failure.Status, Code: failure.Code,
		Class: failure.Class, Retryable: failure.Retryable,
	}
	if failure.Class == problem.Invalid || failure.Class == problem.Conflict {
		left.Detail = failure.Detail
	}
	answer := server.JSON(failure.Status, left)
	answer.MediaType = problem.ContentType
	if failure.RetryAfter > 0 {
		seconds := (failure.RetryAfter + time.Second - 1) / time.Second
		answer.WithHeader("Retry-After", strconv.Itoa(int(seconds)))
	}
	return answer
}

// Problems gives all errors of a contract that form.
func Problems(provided *contract.Contract) map[string]server.Form {
	forms := map[string]server.Form{}
	for _, operation := range provided.Operations() {
		forms[operation.ID] = Problem
	}
	return forms
}
