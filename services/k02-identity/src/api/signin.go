// The way of a person through K02 (K02 LLD part 4, 3; operations pushAuthorization, authorize and
// callback). The first call comes from K01, the other two from the browser of the person.

package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// browserCookie has the value by which K02 recognises the browser that has begun a sign-in. With this
// prefix browsers take the cookie only over TLS and from this host itself.
const browserCookie = "__Host-k02-sign-in"

// SignIn returns the handlers of a sign-in.
func SignIn(provider *signin.Provider, log *slog.Logger) server.Handlers {
	way := &signInWay{provider: provider, log: log}
	return server.Handlers{"pushAuthorization": way.push, "authorize": way.begin, "callback": way.finish}
}

// signInWay answers the operations of a sign-in.
type signInWay struct {
	provider *signin.Provider
	log      *slog.Logger
}

// push answers pushAuthorization.
func (w *signInWay) push(ctx context.Context, request *server.Request) (*server.Answer, error) {
	form, err := url.ParseQuery(string(request.Body))
	if err != nil {
		return nil, fmt.Errorf("read a form that matches the contract: %w", err)
	}
	maxAge := 0
	if text := form.Get("max_age"); text != "" {
		if maxAge, err = strconv.Atoi(text); err != nil {
			return nil, fmt.Errorf("read a number that matches the contract: %w", err)
		}
	}
	uri, err := w.provider.Push(ctx, request.Call.Caller, signin.Request{
		Client: wire.Pseudonym(form.Get("client_id")), Redirect: form.Get("redirect_uri"),
		State: form.Get("state"), Nonce: form.Get("nonce"), Scope: resources(form.Get("scope")),
		Challenge: form.Get("code_challenge"), Key: form.Get("dpop_jkt"),
		Connection: form.Get("idp_hint"), Again: form.Get("prompt") == "login", MaxAge: maxAge,
	})
	if err != nil {
		return nil, notPushed(err)
	}
	return server.JSON(http.StatusCreated, map[string]any{
		"request_uri": uri, "expires_in": int(signin.RequestLife.Seconds()),
	}), nil
}

// resources returns a scope without openid, which only says that the request is for a sign-in.
func resources(text string) tokens.Scope {
	return slices.DeleteFunc(tokens.ParseScope(text), func(entry string) bool { return entry == "openid" })
}

// notPushed makes a problem of what is wrong with a request. Other errors stay as they are.
func notPushed(err error) error {
	var fault *signin.Fault
	switch {
	case errors.As(err, &fault) && fault.Answer == signin.InvalidClient:
		return Catalogue.New("forbidden.identity", problem.WithCause(err))
	case errors.As(err, &fault) && errors.Is(err, signin.ErrUnknownIDM):
		return Catalogue.New("invalid.connection", problem.WithCause(err))
	case errors.As(err, &fault):
		return Catalogue.New("invalid.request", problem.WithCause(err))
	case errors.Is(err, signin.ErrNoIDM):
		return Catalogue.New("unavailable.provider", problem.WithCause(err))
	}
	return err
}

// begin answers authorize.
func (w *signInWay) begin(ctx context.Context, request *server.Request) (*server.Answer, error) {
	browser := browserOf(request)
	if len(browser) != len(rand.Text()) {
		browser = rand.Text()
	}
	client, uri := wire.Pseudonym(request.Query.Get("client_id")), request.Query.Get("request_uri")
	step, err := w.provider.Begin(ctx, client, uri, browser)
	if err != nil {
		return nil, stranded(ctx, err)
	}
	cookie := http.Cookie{
		Name: browserCookie, Value: browser, Path: "/", MaxAge: int(signin.AttemptLife.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	return w.next(ctx, step).WithHeader("Set-Cookie", cookie.String()), nil
}

// finish answers callback.
func (w *signInWay) finish(ctx context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	step, err := w.provider.Finish(ctx, signin.Return{
		Connection: request.Path["connection"], State: query.Get("state"), Browser: browserOf(request),
		Answer: signin.Answer{Code: query.Get("code"), Issuer: query.Get("iss"), Error: query.Get("error")},
	})
	if err != nil {
		return nil, stranded(ctx, err)
	}
	return w.next(ctx, step), nil
}

// browserOf returns the value that K02 has set in the browser, or nothing.
func browserOf(request *server.Request) string {
	cookie, err := request.Original.Cookie(browserCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// next sends the browser on. The log has why a client gets no code; the client learns only what the
// person can do. The address of this page has values of the sign-in, so no other site learns it.
func (w *signInWay) next(ctx context.Context, step *signin.Step) *server.Answer {
	if step.Unnamed {
		w.log.WarnContext(ctx, "names of a person not updated, because the key k02.data is halted",
			"provider", step.Connection, "run", step.Run)
	}
	var refusal *signin.Refusal
	if errors.As(step.Failure, &refusal) {
		level := slog.LevelInfo
		if refusal.NeedsAdministrator() {
			level = slog.LevelWarn // an administrator has to do something
		}
		w.log.Log(ctx, level, "sign-in refused", "provider", step.Connection, "run", step.Run,
			"reason", refusal.Reason, "error", refusal)
	} else if step.Failure != nil {
		w.log.WarnContext(ctx, "sign-in not possible", "provider", step.Connection, "run", step.Run,
			"error", step.Failure)
	}
	return server.Empty(http.StatusFound).
		WithHeader("Location", step.Address).WithHeader("Referrer-Policy", "no-referrer")
}

// stranded makes a problem of an error after which K02 knows no client to which the browser can go. It
// has the run as a reference for the administrator, because the person sees nothing else.
func stranded(ctx context.Context, err error) error {
	var refusal *signin.Refusal
	switch {
	case errors.Is(err, signin.ErrStale):
		err = Catalogue.New("invalid.request", problem.WithCause(err))
	case errors.As(err, &refusal):
		err = Catalogue.New("forbidden.denied", problem.WithCause(err), problem.WithEvidence(refusal.Evidence))
	}
	failure := *Catalogue.From(err)
	if call, inRun := callctx.From(ctx); inRun {
		failure.Detail = "run " + string(call.Run)
	}
	return &failure
}

// Page gives an error the form of a text for the person at the browser: what they can do, and what
// their administrator has to know.
func Page(failure *problem.Problem) *server.Answer {
	status, text := http.StatusInternalServerError, "The sign-in has failed because of an error in the platform."
	switch failure.Class {
	case problem.Invalid, problem.Forbidden:
		status, text = http.StatusBadRequest,
			"This sign-in has expired, or it was begun in another browser. Please go back and start again."
	case problem.Halted:
		status, text = http.StatusServiceUnavailable,
			"The platform is paused. Nobody can sign in until it goes on."
	case problem.Unavailable:
		status, text = http.StatusServiceUnavailable,
			"Nobody can sign in at the moment. Please try again later."
	}
	if failure.Detail != "" {
		text += "\n\nFor your administrator: " + failure.Detail
	}
	return &server.Answer{Status: status, MediaType: "text/plain; charset=utf-8", Raw: []byte(text + "\n")}
}
