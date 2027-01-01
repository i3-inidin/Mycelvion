// Who comes in at the outer door, and in which context their request runs (K01 LLD part 4, 1 and 3).

package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

const (
	// webCaller is what the log and the evidence chain call the web application as a caller.
	webCaller = "outside-web"
	// goingOn and choosing are the operations that get a token for a session themselves.
	goingOn  = "continueSession"
	choosing = "chooseArea"
	// proofHeader has the proof that a request comes from the web application itself.
	proofHeader = "Mycelvion-CSRF"
	// areaHeader has the area for which the application means a request.
	areaHeader = "Mycelvion-Area"
)

// alone are the operations that need nobody but K01. They work also when K02 does not answer, so that the
// application can say what is going on.
var alone = []string{"getSession", "glanceAtSession", "signOut"}

// halting are the operations with which people order halts and end them, in K14.
var halting = []string{"listHalts", "listHaltScopes", "getHalt", "orderHalt", "confirmHalt", "releaseHalt"}

// ofSession returns the operations of the session itself. All of them work during a halt, because whoever is to
// end it has to be signed in, and in the area of the halt.
func ofSession() []string { return append([]string{goingOn, choosing}, alone...) }

// purposes has the purpose of every operation that people call. What somebody calls says what for; the
// caller cannot choose.
var purposes = purposesOf(map[string][]string{
	"answer-question": {
		"listConversations", "startConversation", "getConversation", "deleteConversation", "ask", "search", "cite",
	},
	"learn": {"giveFeedback"},
	"act-on-behalf": {
		"requestAgent", "getAgentRequest", "agentDirectory", "startTask", "getTask", "continueTask",
		"myReferrals", "decideMyReferral", "listUnresolved", "getExecution", "resolveExecution",
	},
	"audit": {
		"myPrivacyRequests", "privacyRequest", "getPrivacyRequest", "getPrivacyExport", "getPrivacyProof",
	},
	"operations": {
		"reportBehaviour", "listIncidents", "getIncident", "updateIncident", "revalidateIncident",
		"listObligations", "listHalts", "listHaltScopes", "getHalt", "orderHalt", "confirmHalt", "releaseHalt",
	},
	"personal-memory": {
		"myDelegations", "delegate", "revokeMyDelegation", "reviewMyDelegations", "myBudgets", "myAssistant",
		"activateMyAssistant", "myMemory", "remember", "changeMemory", "forget", "myStandingOrders",
		"signStandingOrder", "revokeStandingOrder", "enrolOrderKey", "revokeOrderKey", "myInbox",
		"decideInboundRequest", "myAgentActivity", "myMessages", "seenMessages",
	},
	"system.sessions": {"getSession", "glanceAtSession", goingOn, "signOut", choosing},
})

// purposesOf turns the list around.
func purposesOf(operations map[string][]string) map[string]string {
	turned := map[string]string{}
	for purpose, ids := range operations {
		for _, id := range ids {
			turned[id] = purpose
		}
	}
	return turned
}

// admission decides who comes in at the outer door.
type admission struct {
	sessions *session.Service
	limits   *limit.Service
	// origins refuses what the browser itself says comes from another site.
	origins http.CrossOriginProtection
}

// to returns the check for the operations of a contract.
func (a *admission) to(provided *contract.Contract) server.Outside {
	return func(request *http.Request) (callctx.Call, error) {
		operation, _, found := provided.Match(request.Method, request.URL.EscapedPath())
		if !found {
			return callctx.Call{}, errors.New("no such operation")
		}
		call, err := a.admit(request, operation)
		if err != nil {
			return call, Catalogue.From(err)
		}
		return call, nil
	}
}

// admit lets in who shows a session. Somebody without one still gets a run, as the reference for support.
func (a *admission) admit(request *http.Request, operation *contract.Operation) (callctx.Call, error) {
	call := callctx.NewCall(purposes[operation.ID])
	value := cookieOf(request, sessionCookie)
	if value == "" {
		return call, Catalogue.New("forbidden.signed_out")
	}
	call.Caller = webCaller
	if fromElsewhere(request.Header) {
		return call, Catalogue.New("forbidden.foreign_page", problem.WithCause(errors.New("sent by another site")))
	}
	if changes(operation) {
		err := a.origins.Check(request)
		if err == nil && !session.Proves(value, request.Header.Get(proofHeader)) {
			err = errors.New("no valid " + proofHeader)
		}
		if err != nil {
			return call, Catalogue.New("forbidden.foreign_page", problem.WithCause(err))
		}
	}
	if slices.Contains(alone, operation.ID) {
		return call, nil
	}
	ctx, cancel := callctx.With(request.Context(), call)
	defer cancel()
	if operation.ID == goingOn || operation.ID == choosing {
		return call, a.withoutToken(ctx, value, operation.ID)
	}
	token, err := a.sessions.Open(ctx, value)
	if err != nil {
		return call, notOpen(err)
	}
	call.Token = token
	if err := a.count(ctx, limit.Who{Person: token.Subject, Client: token.Client}, operation.ID); err != nil {
		return call, err
	}
	return call, meantForHere(operation, request.Header.Get(areaHeader), token.Area)
}

// meantForHere refuses a request over a session that is meant for another area than that of its token, because
// the person has gone on in another one in the meantime, e.g. in another tab (I-15). Tokens for components come
// from this one, so a later change of the session changes nothing any more. The contract says which operations
// look at the area.
func meantForHere(operation *contract.Operation, meant string, here wire.Area) error {
	switch {
	case !namesArea(operation) || meant == string(here):
		return nil
	case meant == "":
		return Catalogue.New("invalid.request", problem.WithDetail(areaHeader+" is missing"))
	default:
		return Catalogue.New("conflict.area")
	}
}

// namesArea reports whether a request for an operation says for which area it is meant.
func namesArea(operation *contract.Operation) bool {
	return slices.ContainsFunc(operation.Parameters, func(each contract.Parameter) bool {
		return each.In == "header" && each.Name == areaHeader
	})
}

// withoutToken lets in who wants to go on with a session, in the same area or in another one. The handler gets
// the token for it.
func (a *admission) withoutToken(ctx context.Context, value, operation string) error {
	found, err := a.sessions.Look(ctx, value)
	if err != nil {
		return notOpen(err)
	}
	return a.count(ctx, limit.Who{Person: found.Person, Client: session.Client}, operation)
}

// count refuses the request of a person who has used up this minute. What they do with halts counts for
// itself: nobody who has asked for much is kept from stopping something.
func (a *admission) count(ctx context.Context, who limit.Who, operation string) error {
	kinds := []limit.Kind{limit.Calls}
	switch {
	case operation == "ask":
		kinds = append(kinds, limit.Questions)
	case slices.Contains(halting, operation):
		kinds = []limit.Kind{limit.Halts}
	}
	for _, kind := range kinds {
		wait, err := a.limits.Take(ctx, who, kind)
		if err != nil {
			return err
		}
		if wait > 0 {
			return Catalogue.New("unavailable.too_many", problem.WithRetryAfter(wait))
		}
	}
	return nil
}

// fromElsewhere reports whether the browser says that a page of another host has sent a request. The cookie
// of the session comes along from every host of the same site (SameSite=Strict), and also a request that
// changes nothing can get a token, so such a page could keep a session alive. An address from outside the browser
// is not meant ("none"), nor is an old browser that says nothing: for that one the cookie and the proof have to
// do. A sign-in begins under a stricter rule (fromHere).
func fromElsewhere(header http.Header) bool {
	site := header.Get("Sec-Fetch-Site")
	return site == "same-site" || site == "cross-site"
}

// changes reports whether an operation changes something, so that a request over a session has to prove
// that it comes from the application.
func changes(operation *contract.Operation) bool {
	return !slices.ContainsFunc(operation.Security, func(way []string) bool {
		return slices.Equal(way, []string{"session"})
	})
}

// notOpen returns the problem of a session that does not go on.
func notOpen(err error) error {
	if errors.Is(err, session.ErrOver) {
		return because("forbidden.signed_out", err)
	}
	return err
}

// because returns a problem of K01 for an error that K02 has caused. If K02 has refused something, the way back
// to its reason stays, so that the log names it. Nobody outside learns it.
func because(reason string, err error) *problem.Problem {
	made := Catalogue.New(reason, problem.WithCause(err))
	if own, isProblem := problem.As(err); isProblem {
		made.Provider, made.Origin, made.Hops = own.Provider, own.Origin, own.Hops
	}
	return made
}
