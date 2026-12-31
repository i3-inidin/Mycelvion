// Data requests: people open and see them, and holders confirm their part (K17 LLD 3).

package api

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// managePrivacy is the action of K03 with which a data protection officer looks after an area.
const managePrivacy = "privacy.manage"

// Docket keeps the data requests; postgres.Requests does.
type Docket interface {
	Open(ctx context.Context, request *server.Request, wanted requests.Request) (requests.Request, error)
	Find(ctx context.Context, id wire.ID) (requests.Request, error)
	// OfPerson and OfArea return a page and where the next one starts, or an empty ID.
	OfPerson(ctx context.Context, person wire.Pseudonym, after wire.ID) ([]requests.Request, wire.ID, error)
	OfArea(ctx context.Context, area wire.Area, after wire.ID) ([]requests.Request, wire.ID, error)
	Confirm(
		ctx context.Context, id wire.ID, component string, said requests.Confirmation,
	) (wire.EvidenceRef, error)
	// Erasures returns a page of the erasures that a holder has confirmed since a time, and where the next one
	// starts, or an empty ID.
	Erasures(
		ctx context.Context, component string, since time.Time, after wire.ID,
	) ([]requests.Erased, wire.ID, error)
	// Wanted says whether a holder may still act on a request that K17 has sent it.
	Wanted(ctx context.Context, id wire.ID, component string) (bool, error)
	Decide(
		ctx context.Context, request *server.Request, area wire.Area, id wire.ID, decision requests.Decision,
	) (requests.Request, error)
	// Proof returns the proof package of a complete request.
	Proof(ctx context.Context, id wire.ID) ([]byte, error)
	// Export returns a page of what a holder has about the person of a complete access request.
	Export(
		ctx context.Context, request requests.Request, by wire.Pseudonym, holder, after string,
	) (requests.Page, error)
}

// dataRequests answers the operations about data requests.
type dataRequests struct {
	docket Docket
	rights Rights
	people People
}

// Requests returns the operations about data requests.
func Requests(docket Docket, rights Rights, people People) server.Handlers {
	d := dataRequests{docket, rights, people}
	return server.Handlers{
		"openRequest": d.open, "getRequest": d.get, "listRequests": d.list, "confirm": d.confirm,
		"decideRequest": d.decide, "getProofPackage": d.proof, "getExport": d.export, "listErasures": d.erasures,
		"checkRequest": d.check,
	}
}

// open opens a request of the caller, or for somebody else in the area of the caller.
func (d dataRequests) open(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Kind    requests.Kind  `json:"kind"`
		Subject wire.Pseudonym `json:"subject"`
		Note    string         `json:"note"`
	}
	if err := read(request, &body); err != nil {
		return nil, err
	}
	if err := personally(request); err != nil {
		return nil, err
	}
	token := request.Call.Token
	wanted := requests.Request{
		ID: wire.NewID(), Kind: body.Kind, Subject: token.Subject, Opener: token.Subject, Area: token.Area,
		Note: body.Note,
	}
	if body.Subject != "" && body.Subject != token.Subject {
		if err := require(ctx, d.rights, request, managePrivacy); err != nil {
			return nil, err
		}
		if err := d.people.Check(ctx, token.Area, body.Subject); err != nil {
			return nil, err
		}
		wanted.Subject = body.Subject
	}
	made, err := d.docket.Open(ctx, request, wanted)
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusCreated, showRequest(made, wanted.OnBehalf())), nil
}

// get returns a request that the caller may see.
func (d dataRequests) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, officer, err := d.visible(ctx, request)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, showRequest(found, officer)), nil
}

// visible returns a request about the caller, or one of the area for the data protection officer, and which
// of the two it is. Nobody learns whether there is another one.
func (d dataRequests) visible(
	ctx context.Context, request *server.Request,
) (found requests.Request, officer bool, err error) {
	if err := personally(request); err != nil {
		return requests.Request{}, false, err
	}
	if found, err = d.docket.Find(ctx, wire.ID(request.Path["request"])); err != nil {
		return requests.Request{}, false, refusal(err)
	}
	token := request.Call.Token
	if found.Subject == token.Subject {
		return found, false, nil
	}
	if found.Area != token.Area {
		return requests.Request{}, false, refusal(requests.ErrUnknown)
	}
	err = require(ctx, d.rights, request, managePrivacy)
	if denied, known := problem.As(err); known && denied.Class == problem.Forbidden {
		return requests.Request{}, false, refusal(requests.ErrUnknown)
	}
	return found, true, err
}

// proof returns the proof package of a request that the caller may see.
func (d dataRequests) proof(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, _, err := d.visible(ctx, request)
	if err != nil {
		return nil, err
	}
	archive, err := d.docket.Proof(ctx, found.ID)
	if err != nil {
		return nil, refusal(err)
	}
	return &server.Answer{Status: http.StatusOK, Raw: archive, MediaType: "application/zip"}, nil
}

// export returns a page of what a holder has about the person of an access request that the caller may see.
func (d dataRequests) export(ctx context.Context, request *server.Request) (*server.Answer, error) {
	found, _, err := d.visible(ctx, request)
	if err != nil {
		return nil, err
	}
	holder := request.Path["holder"]
	page, err := d.docket.Export(ctx, found, request.Call.Token.Subject, holder, request.Query.Get("after"))
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, struct {
		Holder  string         `json:"holder"`
		Content jsontext.Value `json:"content"`
		Next    string         `json:"next,omitzero"`
	}{holder, page.Content, page.Next}), nil
}

// list returns the requests about the caller, or all of the area for the data protection officer.
func (d dataRequests) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := personally(request); err != nil {
		return nil, err
	}
	token, after := request.Call.Token, wire.ID(request.Query.Get("after"))
	officer := request.Query.Get("all") == "true"
	var found []requests.Request
	var next wire.ID
	var err error
	if !officer {
		found, next, err = d.docket.OfPerson(ctx, token.Subject, after)
	} else if err = require(ctx, d.rights, request, managePrivacy); err == nil {
		found, next, err = d.docket.OfArea(ctx, token.Area, after)
	}
	if err != nil {
		return nil, err
	}
	answer := struct {
		Requests []dataRequest `json:"requests"`
		Next     wire.ID       `json:"next,omitzero"`
	}{make([]dataRequest, len(found)), next}
	for index, each := range found {
		answer.Requests[index] = showRequest(each, officer)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// confirm records what the calling component has done.
func (d dataRequests) confirm(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := forHolders(request); err != nil {
		return nil, err
	}
	said := requests.Confirmation{Round: 1}
	if err := read(request, &said); err != nil {
		return nil, err
	}
	holder, found := holders.Find(request.Call.Caller)
	if !found {
		return nil, refusal(requests.ErrHolder)
	}
	entry, err := d.docket.Confirm(ctx, wire.ID(request.Path["request"]), holder.Component, said)
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusCreated, map[string]any{"evidence": entry}), nil
}

// decide carries out what the data protection officer has decided about a request of the area.
func (d dataRequests) decide(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Decision      requests.Verdict `json:"decision"`
		Holder        string           `json:"holder"`
		Erase         []wire.ID        `json:"erase"`
		Justification string           `json:"justification"`
	}
	if err := read(request, &body); err != nil {
		return nil, err
	}
	if err := require(ctx, d.rights, request, managePrivacy); err != nil {
		return nil, err
	}
	decided, err := d.docket.Decide(ctx, request, request.Call.Token.Area, wire.ID(request.Path["request"]),
		requests.Decision{
			Verdict: body.Decision, Holder: body.Holder, Erase: body.Erase, Justification: body.Justification,
		})
	if err != nil {
		return nil, refusal(err)
	}
	return server.JSON(http.StatusOK, showRequest(decided, true)), nil
}
