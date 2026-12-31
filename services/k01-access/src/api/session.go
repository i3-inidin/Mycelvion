// What the web application does with its session (K01 LLD part 4, 3; operations getSession, glanceAtSession,
// continueSession, chooseArea and signOut).

package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	queued "github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// sessionView is what the application may know about a session.
type sessionView struct {
	Person wire.Pseudonym `json:"person"`
	Area   wire.Area      `json:"area"`
	Areas  []wire.Area    `json:"areas"`
	// Connection is what the next sign-in of the person names, if this one named any.
	Connection  string         `json:"connection,omitzero"`
	SignedIn    wire.Timestamp `json:"signed_in"`
	UnusedUntil wire.Timestamp `json:"unused_until"`
	Ends        wire.Timestamp `json:"ends"`
	// Now is the time by the clock that ends the session; the one of the browser can be wrong.
	Now   wire.Timestamp `json:"now"`
	Proof string         `json:"csrf"`
}

// glance is what the application may know in between, without the person having done anything.
type glance struct {
	Session  sessionView  `json:"session"`
	Messages queued.Count `json:"messages"`
}

// sessionWay answers the operations of a session.
type sessionWay struct {
	sessions *session.Service
	messages Messages
	halts    Halts
	refusals server.Recorder
}

// show answers getSession.
func (w *sessionWay) show(ctx context.Context, request *server.Request) (*server.Answer, error) {
	value := cookieOf(request.Original, sessionCookie)
	found, err := w.sessions.Look(ctx, value)
	return viewed(value, found, err)
}

// glance answers glanceAtSession. It changes nothing and asks nobody but the database of K01.
func (w *sessionWay) glance(ctx context.Context, request *server.Request) (*server.Answer, error) {
	value := cookieOf(request.Original, sessionCookie)
	found, err := w.sessions.Look(ctx, value)
	if err != nil {
		return nil, notOpen(err)
	}
	reader := queued.Reader{Person: found.Person, Area: found.Area, Areas: found.Areas}
	count, err := w.messages.Count(ctx, reader)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, glance{Session: viewOf(value, found), Messages: count}), nil
}

// goOn answers continueSession.
func (w *sessionWay) goOn(ctx context.Context, request *server.Request) (*server.Answer, error) {
	value := cookieOf(request.Original, sessionCookie)
	found, err := w.sessions.GoOn(ctx, value)
	return viewed(value, found, err)
}

// choose answers chooseArea. It works also when the area is halted in which the person is, but not when the
// chosen one is.
func (w *sessionWay) choose(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var chosen struct {
		Area wire.Area `json:"area"`
	}
	if err := request.Decode(&chosen); err != nil {
		return nil, err
	}
	value := cookieOf(request.Original, sessionCookie)
	found, err := w.sessions.ChooseArea(ctx, value, chosen.Area, func() error {
		return haltOf(w.halts, request.Call, chosen.Area)
	})
	if errors.Is(err, session.ErrForeignArea) {
		return nil, w.foreign(ctx, request, value)
	}
	return viewed(value, found, err)
}

// foreign refuses an area that is not one of the person's. K13 learns who it was from their token only, which
// the call does not have, so K01 writes the entry here with that of the area in which they are.
func (w *sessionWay) foreign(ctx context.Context, request *server.Request, value string) error {
	call := request.Call
	token, err := w.sessions.Open(ctx, value)
	if err != nil {
		return notOpen(err)
	}
	call.Token = token
	ctx, cancel := callctx.With(context.WithoutCancel(ctx), call)
	defer cancel()
	denied := Catalogue.New("forbidden.denied", problem.WithCause(session.ErrForeignArea))
	entry, err := w.refusals.Refused(ctx, server.Refusal{
		Operation: request.Operation.ID, Caller: call.Caller, Code: denied.Code,
	})
	if err != nil {
		return err
	}
	denied.Evidence = &entry
	return denied
}

// leave answers signOut. After it the browser forgets the cookie, which opens nothing any more.
func (w *sessionWay) leave(ctx context.Context, request *server.Request) (*server.Answer, error) {
	// There are more ways to write a boolean that the check of the request lets through.
	onlyIfOver, err := strconv.ParseBool(cmp.Or(request.Query.Get("only_if_over"), "false"))
	if err != nil {
		return nil, err
	}
	end := w.sessions.SignOut
	if onlyIfOver {
		end = w.sessions.SignOutIfOver
	}
	err = end(ctx, cookieOf(request.Original, sessionCookie))
	if errors.Is(err, session.ErrGoesOn) {
		return nil, Catalogue.New("conflict.goes_on", problem.WithCause(err))
	}
	if err != nil {
		return nil, notOpen(err)
	}
	return keeping(server.Empty(http.StatusNoContent), opening("", -1)), nil
}

// viewed returns the answer about a session.
func viewed(value string, found *session.Session, err error) (*server.Answer, error) {
	if err != nil {
		return nil, notOpen(err)
	}
	return server.JSON(http.StatusOK, viewOf(value, found)), nil
}

func viewOf(value string, found *session.Session) sessionView {
	return sessionView{
		Person: found.Person, Area: found.Area, Areas: found.Areas,
		Connection: found.Connection, SignedIn: wire.At(found.SignedIn),
		UnusedUntil: wire.At(found.UnusedUntil()), Ends: wire.At(found.Ends), Now: wire.At(found.Now),
		Proof: session.Proof(value),
	}
}
