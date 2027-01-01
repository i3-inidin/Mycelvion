// The operations of the catalogue: providers, models, quality results and routing rules (K10 LLD 5.1).

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// manage is the right to see and change what K10 chooses models by.
const manage = "model.manage"

// installation is what providers and models belong to; the rules of an area are its own.
var installation = decision.Resource{Type: "ModelCatalogue", ID: "installation"}

// Entries is where the catalogue is kept.
type Entries interface {
	// Read returns the catalogue with the rules of an area.
	Read(ctx context.Context, area wire.Area) (*catalogue.View, error)
	// Change carries out a request in one transaction, and a repeated one not again.
	Change(ctx context.Context, request *server.Request,
		work func(catalogue.Records) (*server.Answer, error)) (*server.Answer, error)
}

// Rights asks K03; a denial is an error.
type Rights interface {
	Require(ctx context.Context, question decision.Question) error
}

// administration answers the operations of the catalogue.
type administration struct {
	entries Entries
	rights  Rights
	changes *catalogue.Administration
}

// Administration returns the handlers of the catalogue.
func Administration(entries Entries, rights Rights) server.Handlers {
	made := &administration{entries, rights, catalogue.NewAdministration(Catalogue)}
	return server.Handlers{
		"listProviders": made.listProviders, "addProvider": made.addProvider, "changeProvider": made.changeProvider,
		"listModels": made.listModels, "addModel": made.addModel, "changeModel": made.changeModel,
		"recordQuality":    made.recordQuality,
		"listRoutingRules": made.listRules, "replaceRoutingRules": made.replaceRules,
	}
}

// listProviders returns all providers, also withdrawn ones.
func (a *administration) listProviders(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.mayRead(ctx, request); err != nil {
		return nil, err
	}
	view, err := a.entries.Read(ctx, "")
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, view.Providers), nil
}

// addProvider adds a provider.
func (a *administration) addProvider(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var entry catalogue.Provider
	if err := request.Decode(&entry); err != nil {
		return nil, err
	}
	return a.open(ctx, request, installation, func(records catalogue.Records) (*server.Answer, error) {
		return created(a.changes.AddProvider(ctx, records, entry))
	})
}

// changeProvider replaces a provider.
func (a *administration) changeProvider(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var entry catalogue.Provider
	if err := request.Decode(&entry); err != nil {
		return nil, err
	}
	on, err := baseFor(request, "provider", entry.ID)
	if err != nil {
		return nil, err
	}
	return a.change(ctx, request, installation, func(records catalogue.Records) (*server.Answer, error) {
		return ok(a.changes.ChangeProvider(ctx, records, entry, on))
	})
}

// mayRead lets the components that the contract names read on their own account. K01 only shows providers
// and models to a person who has the right.
func (a *administration) mayRead(ctx context.Context, request *server.Request) error {
	switch {
	case request.Call.Token != nil:
		return a.require(ctx, installation)
	case strings.HasPrefix(request.Call.Caller, "k01"):
		return Catalogue.New("forbidden.denied", problem.WithCause(errors.New("no person behind the call")))
	}
	return nil
}

// listModels returns all models.
func (a *administration) listModels(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.mayRead(ctx, request); err != nil {
		return nil, err
	}
	view, err := a.entries.Read(ctx, "")
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, view.Models), nil
}

// addModel adds a model.
func (a *administration) addModel(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var entry catalogue.Model
	if err := request.Decode(&entry); err != nil {
		return nil, err
	}
	return a.open(ctx, request, installation, func(records catalogue.Records) (*server.Answer, error) {
		return created(a.changes.AddModel(ctx, records, entry))
	})
}

// changeModel replaces a model.
func (a *administration) changeModel(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var entry catalogue.Model
	if err := request.Decode(&entry); err != nil {
		return nil, err
	}
	on, err := baseFor(request, "model", entry.ID)
	if err != nil {
		return nil, err
	}
	return a.change(ctx, request, installation, func(records catalogue.Records) (*server.Answer, error) {
		return ok(a.changes.ChangeModel(ctx, records, entry, on))
	})
}

// recordQuality adds a result of the quality runner, the only caller the contract allows.
func (a *administration) recordQuality(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var result catalogue.Result
	if err := request.Decode(&result); err != nil {
		return nil, err
	}
	return a.entries.Change(ctx, request, func(records catalogue.Records) (*server.Answer, error) {
		return created(a.changes.Record(ctx, records, request.Path["model"], result))
	})
}

// listRules returns the rules of the area of the token.
func (a *administration) listRules(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	if err := a.require(ctx, rulesOf(area)); err != nil {
		return nil, err
	}
	view, err := a.entries.Read(ctx, area)
	if err != nil {
		return nil, err
	}
	return withRevision(view.Rules), nil
}

// replaceRules replaces the rules of an area. K03 refuses the rules of any other area than that of
// the token.
func (a *administration) replaceRules(ctx context.Context, request *server.Request) (*server.Answer, error) {
	next := catalogue.Rules{Area: wire.Area(request.Query.Get("area"))}
	if err := request.Decode(&next.List); err != nil {
		return nil, err
	}
	revision, err := revisionOf(request)
	if err != nil {
		return nil, err
	}
	return a.open(ctx, request, rulesOf(next.Area), func(records catalogue.Records) (*server.Answer, error) {
		kept, err := a.changes.ReplaceRules(ctx, records, next, revision)
		if err != nil {
			return nil, err
		}
		return withRevision(*kept), nil
	})
}

// change asks for the right and then carries out the request once.
func (a *administration) change(
	ctx context.Context, request *server.Request, scope decision.Resource,
	work func(catalogue.Records) (*server.Answer, error),
) (*server.Answer, error) {
	if err := a.require(ctx, scope); err != nil {
		return nil, err
	}
	return a.entries.Change(ctx, request, work)
}

// open is change for what can lead texts to another provider or model than before, so the person must have signed
// in a short time ago. Whoever has no right learns only that.
func (a *administration) open(
	ctx context.Context, request *server.Request, scope decision.Resource,
	work func(catalogue.Records) (*server.Answer, error),
) (*server.Answer, error) {
	if err := a.require(ctx, scope); err != nil {
		return nil, err
	}
	if err := a.changes.Freshly(signedIn(request)); err != nil {
		return nil, err
	}
	return a.entries.Change(ctx, request, work)
}

// signedIn returns when the person behind a request has signed in at the IDM.
func signedIn(request *server.Request) time.Time { return time.Unix(request.Call.Token.AuthTime, 0) }

// require returns nil only when the person may manage the scope.
func (a *administration) require(ctx context.Context, scope decision.Resource) error {
	return a.rights.Require(ctx, decision.Question{Action: manage, Resource: scope})
}

// rulesOf is what the rules of an area are for K03 (K03 LLD 4.1).
func rulesOf(area wire.Area) decision.Resource {
	return decision.Resource{
		Type: "ModelCatalogue", ID: "area/" + string(area), Attributes: map[string]any{"area": area},
	}
}

// baseFor returns what a change of an entry is based on. The body has to be about the entry of the path.
func baseFor(request *server.Request, parameter, id string) (catalogue.Base, error) {
	if request.Path[parameter] != id {
		return catalogue.Base{}, Catalogue.New("invalid.request", problem.WithDetail("id is not that of the path"))
	}
	revision, err := revisionOf(request)
	return catalogue.Base{Revision: revision, SignedIn: signedIn(request)}, err
}

// revisionOf reads the header If-Match, whose form the contract has checked.
func revisionOf(request *server.Request) (int, error) {
	return strconv.Atoi(strings.Trim(request.Header.Get("If-Match"), `"`))
}

// withRevision returns rules with their revision for the next change.
func withRevision(rules catalogue.Rules) *server.Answer {
	return server.JSON(http.StatusOK, rules.List).WithHeader("ETag", strconv.Quote(strconv.Itoa(rules.Revision)))
}

// created and ok return an entry as it is after the change.
func created(entry any, err error) (*server.Answer, error) {
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, entry), nil
}

func ok(entry any, err error) (*server.Answer, error) {
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, entry), nil
}
