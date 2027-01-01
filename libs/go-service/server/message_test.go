// Tests of bodies that match their contract and still cannot be read as the type of a component.

package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestAMalformedValueThatTheSchemaAllowsIsAMistakeOfTheCaller(t *testing.T) {
	type hashed struct {
		Text wire.Hash `json:"text"`
	}
	type counted struct {
		Text  string         `json:"text"`
		Count uint8          `json:"count"`
		More  []int8         `json:"more"`
		At    wire.Timestamp `json:"at"`
	}
	type unknown struct {
		Text int `json:"text"`
	}
	const wrong, defect = "k09.invalid.request", "k09.internal.unexpected"
	for name, each := range map[string]struct {
		body string
		into any
		code string
		// place is where the value is.
		place string
	}{
		"a hash that is too short":            {`{"text":"sha256:a"}`, &hashed{}, wrong, "/text"},
		"a time that is not in UTC":           {`{"text":"a","at":"2026-12-31T11:00:00+01:00"}`, &counted{}, wrong, "/at"},
		"a whole number with a fraction":      {`{"text":"a","count":2.0}`, &counted{}, wrong, "/count"},
		"a whole number with an exponent":     {`{"text":"a","count":2e0}`, &counted{}, wrong, "/count"},
		"a number that is too large":          {`{"text":"a","count":300}`, &counted{}, wrong, "/count"},
		"a number that is far too large":      {`{"text":"a","count":1e30}`, &counted{}, wrong, "/count"},
		"the first of several":                {`{"text":"a","more":[1,2,3.0,4,5.0]}`, &counted{}, wrong, "/more/2"},
		"a type that the schema does not say": {`{"text":"a"}`, &unknown{}, defect, ""},
	} {
		t.Run(name, func(t *testing.T) {
			running := start(t, func(settings *server.Settings) {
				settings.Provided[0].Handlers["writeNote"] = func(
					_ context.Context, request *server.Request,
				) (*server.Answer, error) {
					return nil, request.Decode(each.into)
				}
			})
			_, received := running.exchange("k05", http.MethodPost, "/v1/notes", each.body, nil)
			if received == nil || received.Code != each.code {
				t.Fatalf("answered with %v and not with %q", received, each.code)
			}
			// The detail is the text of the error, which the log has as well. It has nothing of the value.
			expected := ""
			if each.place != "" {
				expected = "decode body of writeNote: a value in the body is malformed: " + each.place
			}
			if received.Detail != expected {
				t.Errorf("the detail is %q", received.Detail)
			}
		})
	}
}
