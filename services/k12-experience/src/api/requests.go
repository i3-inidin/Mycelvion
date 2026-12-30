// What the operations have in common: who calls, reading a request, recognising a repeat, and refusing.

package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Hashes knows people and contents by keyed hashes; pseudonyms.Hashes does.
type Hashes interface {
	Person(ctx context.Context, period people.Period, person wire.Pseudonym) (people.Hash, error)
	Content(ctx context.Context, period people.Period, content []byte) ([]byte, error)
}

// recorded is the answer to everything that is kept with an entry in the evidence chain.
type recorded struct {
	Evidence wire.EvidenceRef `json:"evidence"`
}

// refusals has the code of the contract for each error of the domain.
var refusals = map[error]string{
	runs.ErrOrigin: "forbidden.origin", entries.ErrFull: "conflict.full",
	entries.ErrOther: "conflict.idempotency", entries.ErrUnknown: "invalid.not_found",
	reports.ErrPeriod: "invalid.request",
}

// refusal returns the error of the contract for an error of the domain, and any other as it is.
func refusal(err error) error {
	for reason, code := range refusals {
		if errors.Is(err, reason) {
			return Catalogue.New(code, problem.WithCause(err))
		}
	}
	return err
}

// read reads a body that matches the contract.
func read(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request",
			problem.WithDetail("a value in the body cannot be read"), problem.WithCause(err))
	}
	return nil
}

// component returns the component that calls, e.g. k05 for each of its units.
func component(request *server.Request) string {
	number, _, _ := strings.Cut(request.Call.Caller, "-")
	return number
}

// key returns the key with which the caller marks repeats of a request.
func key(request *server.Request) string {
	return request.Header.Get("Idempotency-Key")
}

// fingerprint returns a keyed hash over everything that a request says and who is behind it. The order
// of the members in the body does not matter.
func fingerprint(
	ctx context.Context, hashes Hashes, period people.Period, request *server.Request,
) ([]byte, error) {
	body, err := wire.CanonicalJSON(request.Body)
	if err != nil {
		return nil, Catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	token := request.Call.Token
	return hashes.Content(ctx, period, []byte(strings.Join([]string{
		request.Operation.ID, component(request), string(token.Subject), string(token.Acting()),
		key(request), request.Path["run"], string(body),
	}, "\n")))
}

// repeated answers a request whose key has been used. Only the same request gets the same answer.
func repeated(before runs.Sent, content []byte) (*server.Answer, error) {
	if !bytes.Equal(before.Content, content) {
		return nil, Catalogue.New("conflict.idempotency")
	}
	return server.JSON(http.StatusCreated, recorded{before.Evidence}), nil
}

// entry is an evidence entry that a repeat of its request writes again without a second effect.
func entry(kind string, content []byte, fields map[string]any) evidence.Entry {
	return evidence.Entry{Type: kind, Key: hex.EncodeToString(content), Fields: fields}
}
