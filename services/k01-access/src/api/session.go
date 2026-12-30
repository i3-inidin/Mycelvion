// What the web application does with its session (K01 LLD part 4, 3; operations getSession, chooseArea and
// signOut).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// sessionView is what the application may know about a session.
type sessionView struct {
	Person      wire.Pseudonym `json:"person"`
	Area        wire.Area      `json:"area"`
	Areas       []wire.Area    `json:"areas"`
	SignedIn    wire.Timestamp `json:"signed_in"`
	UnusedUntil wire.Timestamp `json:"unused_until"`
	Ends        wire.Timestamp `json:"ends"`
	Proof       string         `json:"csrf"`
}

// sessionWay answers the operations of a session.
type sessionWay struct {
	sessions *session.Service
}

// show answers getSession.
func (w *sessionWay) show(ctx context.Context, request *server.Request) (*server.Answer, error) {
	value := cookieOf(request.Original, sessionCookie)
	found, err := w.sessions.Look(ctx, value)
	return viewed(value, found, err)
}

// choose answers chooseArea.
func (w *sessionWay) choose(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var chosen struct {
		Area wire.Area `json:"area"`
	}
	if err := request.Decode(&chosen); err != nil {
		return nil, err
	}
	value := cookieOf(request.Original, sessionCookie)
	found, err := w.sessions.ChooseArea(ctx, value, chosen.Area)
	return viewed(value, found, err)
}

// leave answers signOut. The browser forgets the cookie, which opens nothing any more.
func (w *sessionWay) leave(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := w.sessions.SignOut(ctx, cookieOf(request.Original, sessionCookie)); err != nil {
		return nil, notOpen(err)
	}
	gone := opening("")
	gone.MaxAge = -1
	return server.Empty(http.StatusNoContent).WithHeader("Set-Cookie", gone.String()), nil
}

// viewed returns the answer about a session.
func viewed(value string, found *session.Session, err error) (*server.Answer, error) {
	if err != nil {
		return nil, notOpen(err)
	}
	return server.JSON(http.StatusOK, sessionView{
		Person: found.Person, Area: found.Area, Areas: found.Areas, SignedIn: wire.At(found.SignedIn),
		UnusedUntil: wire.At(found.UnusedUntil()), Ends: wire.At(found.Ends), Proof: session.Proof(value),
	}), nil
}
