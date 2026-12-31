// What an exchange without a result means (K10 LLD 1.2), and what the log may say about it.

package outside

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

const (
	// statusOverloaded is the status with which some providers refuse a call because of their load.
	statusOverloaded = 529
	maxRefusal       = 64 << 10
	// maxWait bounds the time for which a provider can keep itself out of the choice.
	maxWait = 5 * time.Minute
	// callOperation stands for the operations of a model server, which are no contract of ours.
	callOperation = "call"

	failed = "unavailable.provider_failed"
	busy   = "unavailable.provider_busy"
	late   = "unavailable.provider_timeout"
)

// meaningOf returns the reason that a status stands for.
func meaningOf(status int) string {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "unavailable.credential"
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return "invalid.model_input"
	case http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusServiceUnavailable, statusOverloaded:
		return busy
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return late
	}
	return failed
}

// refused returns the problem for an answer without a result.
func (w *way) refused(response *http.Response) error {
	if w.program != "" {
		if received, err := problem.Read(response); err == nil {
			return w.fromCompanion(received)
		}
	}
	// An answer that cannot be read has no words; then its status is all there is to say.
	text, _ := io.ReadAll(io.LimitReader(response.Body, maxRefusal))
	// AWS names the kind of the error in a header, before the address of its description.
	kind, _, _ := strings.Cut(response.Header.Get("X-Amzn-Errortype"), ":")
	cause := fmt.Errorf("%s answered with status %d%s", w.host, response.StatusCode, calls.Reason(text, kind))
	wait := waitOf(response.Header.Get("Retry-After"), time.Now())
	return w.catalogue.New(meaningOf(response.StatusCode), problem.WithCause(cause), problem.WithRetryAfter(wait))
}

// fromCompanion passes on what the companion before a model server says itself.
func (w *way) fromCompanion(received *problem.Problem) error {
	meaning := failed
	switch {
	case received.HasReason("unavailable.overloaded"):
		meaning = busy
	case received.HasReason("unavailable.deadline"):
		meaning = late
	}
	return w.catalogue.New(meaning,
		problem.Via(w.program, callOperation, received), problem.WithRetryAfter(received.RetryAfter))
}

// waitOf reads after how long a call can succeed: a number of seconds or a point in time. Nothing
// usable gives zero.
func waitOf(text string, now time.Time) time.Duration {
	wait := time.Duration(0)
	if seconds, err := strconv.Atoi(text); err == nil {
		wait = min(time.Duration(seconds), maxWait/time.Second) * time.Second
	} else if moment, err := http.ParseTime(text); err == nil {
		wait = moment.Sub(now)
	}
	return min(max(wait, 0), maxWait)
}

// withoutContent returns the error of an exchange that broke off. Some errors of the standard library
// repeat what they could not read, which is a text of the provider; of those only the kind is left.
func withoutContent(err error) error {
	var (
		outer       *url.Error
		slow        net.Error
		connection  *net.OpError
		certificate *tls.CertificateVerificationError
	)
	inner := err
	if errors.As(err, &outer) {
		inner = outer.Err
	}
	ended := errors.Is(inner, io.EOF) || errors.Is(inner, io.ErrUnexpectedEOF)
	inTime := !errors.As(inner, &slow) || !slow.Timeout()
	if ended || !inTime || errors.As(inner, &connection) || errors.As(inner, &certificate) {
		return err
	}
	return fmt.Errorf("the exchange broke off (%T)", inner)
}
