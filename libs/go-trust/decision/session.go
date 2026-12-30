// What an agent session has touched so far, on its way from the session proxy of K06 through a
// crossing to K03 (K06 LLD 4, I-07).

package decision

import (
	"fmt"
	"net/http"
	"regexp"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

const (
	// SessionHeader is the header in which the session proxy sends the marks of a session.
	SessionHeader = "Mycelvion-Session"
	// sessionProxy is the only workload that may send them.
	sessionProxy = "k06-proxy"
)

var sessionPattern = regexp.MustCompile(`^ui=([01]); sd=([01]); ee=([01])$`)

// Session holds the marks of an agent session. K03 forbids some actions depending on them.
type Session struct {
	UntrustedInput bool `json:"untrusted_input"`
	SensitiveData  bool `json:"sensitive_data"`
	ExternalEffect bool `json:"external_effect"`
}

// SessionOf returns the marks that came with a call, or nil when it has none. Marks from anybody but
// the session proxy are an error, because nobody else knows them.
func SessionOf(call callctx.Call, header http.Header) (*Session, error) {
	values := header.Values(SessionHeader)
	if len(values) == 0 {
		return nil, nil
	}
	marks := sessionPattern.FindStringSubmatch(values[0])
	switch {
	case call.Caller != sessionProxy:
		return nil, fmt.Errorf("%s comes only from %s", SessionHeader, sessionProxy)
	case len(values) > 1 || marks == nil:
		return nil, fmt.Errorf("%s is malformed", SessionHeader)
	}
	return &Session{
		UntrustedInput: marks[1] == "1", SensitiveData: marks[2] == "1", ExternalEffect: marks[3] == "1",
	}, nil
}
