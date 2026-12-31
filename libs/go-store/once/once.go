// Package once lets a component carry out a request with an Idempotency-Key one time; a repeat gets the
// answer of the first request. Key and answer are part of the transaction of the change, so there is
// never a change without its answer or an answer without its change.
package once

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const header = "Idempotency-Key"

// A key stands for its request for 24 hours. Every request with a key removes a few that are older, so
// the table never holds much more than one day.
const (
	insert = `INSERT INTO once (caller, operation, key, content) VALUES ($1, $2, $3, $4)
		ON CONFLICT (caller, operation, key) DO UPDATE SET content = excluded.content, answer = NULL, created = now()
		WHERE once.created < now() - interval '24 hours'`
	keep   = "UPDATE once SET answer = $4 WHERE caller = $1 AND operation = $2 AND key = $3"
	recall = "SELECT content, answer FROM once WHERE caller = $1 AND operation = $2 AND key = $3"
	forget = `DELETE FROM once WHERE ctid = ANY (ARRAY(SELECT ctid FROM once
		WHERE created < now() - interval '24 hours' LIMIT 10 FOR UPDATE SKIP LOCKED))`
	erase = "DELETE FROM once WHERE $1 = ANY (string_to_array(caller, ' '))"
)

// place is where a request is remembered.
type place struct{ caller, operation, key string }

// kept is an answer as it is stored.
type kept struct {
	Status    int         `json:"status"`
	Header    http.Header `json:"header,omitzero"`
	MediaType string      `json:"media_type,omitzero"`
	Body      []byte      `json:"body,omitzero"`
}

// Do runs the work of a request and remembers its answer in the same transaction. When the same caller
// has sent the same request with this key within 24 hours, the work does not run and the answer of that
// time comes back. The same key with another request is conflict.idempotency. An error is not
// remembered, because its transaction changes nothing. A request without a key just runs.
//
// The answer is stored as it is sent. An operation whose answer has content that the component must not
// keep in the clear needs another way.
func Do(
	ctx context.Context, tx pgx.Tx, catalogue *problem.Catalogue, request *server.Request,
	work func() (*server.Answer, error),
) (*server.Answer, error) {
	key := request.Header.Get(header)
	if key == "" {
		return work()
	}
	at := place{caller(request.Call), request.Operation.Contract().Name + " " + request.Operation.ID, key}
	content, err := fingerprint(request)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, forget); err != nil {
		return nil, err
	}
	// A second request with the key waits here until the transaction of the first one has ended.
	added, err := tx.Exec(ctx, insert, at.caller, at.operation, at.key, content)
	if err != nil {
		return nil, err
	}
	if added.RowsAffected() == 0 {
		return repeat(ctx, tx, catalogue, at, content)
	}
	answer, err := work()
	if err != nil {
		return nil, err
	}
	text, err := encode(answer)
	if err != nil {
		return nil, fmt.Errorf("remember the answer of %s: %w", at.operation, err)
	}
	if _, err := tx.Exec(ctx, keep, at.caller, at.operation, at.key, text); err != nil {
		return nil, err
	}
	return answer, nil
}

// Erase removes what is remembered of the requests of a person whose data is erased, and reports whether
// there was anything. A repeat of one of them would be carried out as a new request.
func Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error) {
	erased, err := tx.Exec(ctx, erase, string(person))
	return erased.RowsAffected() > 0, err
}

// caller returns who sent a key: the component and, when there is one, the person or agent behind it.
// A key of one person never finds the answer another person got.
func caller(call callctx.Call) string {
	if call.Token == nil {
		return call.Caller
	}
	return call.Caller + " " + string(call.Token.Subject) + " " + string(call.Token.Acting())
}

// fingerprint returns a hash over everything that decides what a request means. The order of the members
// in a JSON body does not.
func fingerprint(request *server.Request) (string, error) {
	body := request.Body
	if request.MediaType == "application/json" {
		canonical, err := wire.CanonicalJSON(body)
		if err != nil {
			return "", fmt.Errorf("compare a repeated request: %w", err)
		}
		body = canonical
	}
	text, err := json.Marshal(struct {
		Path      map[string]string
		Query     url.Values
		MediaType string
		Body      []byte
	}{request.Path, request.Query, request.MediaType, body}, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("compare a repeated request: %w", err)
	}
	return string(wire.SHA256(text)), nil
}

// repeat returns the answer of the first request.
func repeat(
	ctx context.Context, tx pgx.Tx, catalogue *problem.Catalogue, at place, content string,
) (*server.Answer, error) {
	var before string
	var text []byte
	if err := tx.QueryRow(ctx, recall, at.caller, at.operation, at.key).Scan(&before, &text); err != nil {
		return nil, err
	}
	if before != content {
		return nil, catalogue.New("conflict.idempotency")
	}
	var answer kept
	if err := json.Unmarshal(text, &answer); err != nil {
		return nil, fmt.Errorf("read the remembered answer of %s: %w", at.operation, err)
	}
	return &server.Answer{
		Status: answer.Status, Header: answer.Header, MediaType: answer.MediaType, Raw: answer.Body,
	}, nil
}

// encode turns an answer into the form in which it is stored.
func encode(answer *server.Answer) ([]byte, error) {
	if answer.Stream != nil {
		return nil, errors.New("a stream cannot be repeated")
	}
	body := answer.Raw
	if answer.Body != nil {
		text, err := json.Marshal(answer.Body, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		body = text
	}
	return json.Marshal(kept{answer.Status, answer.Header, answer.MediaType, body})
}
