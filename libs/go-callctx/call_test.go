// Tests of the context headers: complete contexts pass unchanged, everything else is refused.

package callctx

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestContextTravelsWithTheCall(t *testing.T) {
	first := NewCall("system.secret-read")
	first.Deadline = time.Now().Add(time.Minute).Truncate(time.Millisecond)
	header := http.Header{}
	first.Write(header)
	second, err := Read(header)
	if err != nil {
		t.Fatal(err)
	}
	if second.Purpose != first.Purpose || second.Run != first.Run || !second.Deadline.Equal(first.Deadline) {
		t.Errorf("%+v became %+v", first, second)
	}
	if second.Trace.ID != first.Trace.ID || second.Trace.Parent != first.Trace.Span ||
		second.Trace.Span == first.Trace.Span {
		t.Errorf("trace %+v became %+v; a step below the first expected", first.Trace, second.Trace)
	}
	if next := second.Trace.Next(); next.Parent != second.Trace.Span || next.Span == second.Trace.Span {
		t.Errorf("trace %+v led to %+v", second.Trace, next)
	}
	ctx, cancel := With(context.Background(), second)
	defer cancel()
	if end, set := ctx.Deadline(); !set || !end.Equal(second.Deadline) {
		t.Error("the context does not end at the deadline of the call")
	}
	if found, ok := From(ctx); !ok || found.Run != first.Run {
		t.Error("the context does not carry the call")
	}
	if _, ok := From(context.Background()); ok {
		t.Error("a call was found in an empty context")
	}
}

func TestIncompleteContextIsRefused(t *testing.T) {
	const zeros = "00-00000000000000000000000000000000-0000000000000000-00"
	for name, change := range map[string]func(http.Header){
		"no purpose":         func(h http.Header) { h.Del(HeaderPurpose) },
		"malformed purpose":  func(h http.Header) { h.Set(HeaderPurpose, "Answer a question") },
		"two purposes":       func(h http.Header) { h.Add(HeaderPurpose, "audit") },
		"no run":             func(h http.Header) { h.Del(HeaderRun) },
		"run of version 4":   func(h http.Header) { h.Set(HeaderRun, "7f8bbd1e-7f3a-4c1c-9f51-3b7d1d9c0a11") },
		"no trace":           func(h http.Header) { h.Del(HeaderTrace) },
		"empty trace":        func(h http.Header) { h.Set(HeaderTrace, zeros) },
		"malformed deadline": func(h http.Header) { h.Set(HeaderDeadline, "in a minute") },
		"local deadline":     func(h http.Header) { h.Set(HeaderDeadline, "2026-12-30T10:00:00+02:00") },
	} {
		header := http.Header{}
		NewCall("answer-question").Write(header)
		change(header)
		if _, err := Read(header); !errors.Is(err, ErrContext) {
			t.Errorf("%s: got %v, want ErrContext", name, err)
		}
	}
}

func TestCallOnOwnAccountHasNoToken(t *testing.T) {
	call := NewCall("operations")
	call.Token = &Token{Subject: person}
	ctx, cancel := With(context.Background(), call)
	defer cancel()
	own, end := OnOwnAccount(ctx)
	defer end()
	if found, inRun := From(own); !inRun || found.Token != nil || found.Run != call.Run {
		t.Errorf("own call %+v", found)
	}
	if kept, _ := From(ctx); kept.Token == nil {
		t.Error("the token is gone from the call itself")
	}
}
