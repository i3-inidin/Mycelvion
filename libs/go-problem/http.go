// Problems as HTTP answers (application/problem+json, RFC 9457).

package problem

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

const (
	// ContentType is the media type of a problem.
	ContentType = "application/problem+json"
	// Event is the name of the event with which a stream ends that failed after it had begun. Its
	// message is the problem.
	Event = "error"
)

// maxBody bounds what is read of an error answer.
const maxBody = 64 << 10

var codePattern = regexp.MustCompile(
	`^k[0-9]{2}\.(forbidden|halted|invalid|unavailable|conflict|internal)\.[a-z0-9_]+$`)

// ErrNotAProblem is returned for an error answer that is not a well-formed problem.
var ErrNotAProblem = errors.New("answer is not a problem")

// Write sends a problem as the answer to a request.
func Write(w http.ResponseWriter, p *Problem) error {
	body, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode problem: %w", err)
	}
	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if p.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(roundUpSeconds(p.RetryAfter)))
	}
	w.WriteHeader(p.Status)
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("send problem: %w", err)
	}
	return nil
}

// Read decodes the problem in an answer. An answer without a well-formed problem gives
// ErrNotAProblem; the caller treats that as an invalid answer, never as success.
func Read(response *http.Response) (*Problem, error) {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != ContentType {
		return nil, fmt.Errorf("status %d with content type %q: %w",
			response.StatusCode, response.Header.Get("Content-Type"), ErrNotAProblem)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotAProblem, err)
	}
	received, err := Decode(body)
	if err != nil {
		return nil, err
	}
	if received.Status != response.StatusCode {
		return nil, fmt.Errorf("code %.80q with status %d in an answer with status %d: %w",
			received.Code, received.Status, response.StatusCode, ErrNotAProblem)
	}
	if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds > 0 {
		received.RetryAfter = time.Duration(seconds) * time.Second
	}
	return received, nil
}

// Decode reads the message of an Event. Anything but a well-formed problem gives ErrNotAProblem.
func Decode(message []byte) (*Problem, error) {
	var received Problem
	if err := json.Unmarshal(message, &received); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotAProblem, err)
	}
	if !codePattern.MatchString(received.Code) {
		return nil, fmt.Errorf("code %.80q: %w", received.Code, ErrNotAProblem)
	}
	return &received, nil
}

// roundUpSeconds converts a wait to whole seconds, never to fewer than asked for.
func roundUpSeconds(wait time.Duration) int {
	return int((wait + time.Second - 1) / time.Second)
}
