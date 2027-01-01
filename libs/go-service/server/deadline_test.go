// Tests of the end of a call: the work ends while the caller still waits for the answer.

package server_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// until sets the deadline of a request.
func until(end time.Time) func(*http.Request) {
	return func(request *http.Request) { request.Header.Set("Mycelvion-Deadline", wire.At(end).String()) }
}

func TestWorkEndsWhileItsCallerWaits(t *testing.T) {
	type ends struct{ work, call time.Time }
	seen := make(chan ends, 1)
	running := start(t, func(settings *server.Settings) {
		look := func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			end, _ := ctx.Deadline()
			seen <- ends{end, request.Call.Deadline}
			return server.JSON(http.StatusOK, note{"seen"}), nil
		}
		settings.Provided[0].Handlers["readNote"] = look
		settings.Provided[0].Handlers["readOpen"] = look
	})
	for _, path := range []string{"/v1/notes/1", "/v1/open"} {
		for left, most := range map[time.Duration]time.Duration{
			time.Minute:     200 * time.Millisecond,
			2 * time.Second: 200 * time.Millisecond,
			time.Second:     100 * time.Millisecond,
		} {
			end := time.Now().Add(left)
			if _, code := running.call("k05", "GET", path, "", until(end)); code != "" {
				t.Fatalf("%s with %s: %s", path, left, code)
			}
			given := <-seen
			if early := end.Sub(given.work); early < most/2 || early > most+time.Millisecond {
				t.Errorf("%s with %s: the work ends %s before its caller", path, left, early)
			}
			if !given.call.Equal(given.work) {
				t.Errorf("%s with %s: what the work asks for ends at another time", path, left)
			}
		}
	}
}

func TestTheCheckOfATokenEndsInTime(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Verifier.Keys = func(ctx context.Context, _ func(jose.KeySet) error) error {
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
			return errors.Join(jose.ErrNoKeys, ctx.Err())
		}
	})
	_, code := running.call("k05", "DELETE", "/v1/notes/1", "", func(request *http.Request) {
		request.Header.Set("Authorization", "Bearer a.b.c")
		until(time.Now().Add(time.Second))(request)
	})
	if code != "k09.unavailable.deadline" {
		t.Errorf("code %q", code)
	}
}
