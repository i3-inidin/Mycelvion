// Package registry asks K04 what is admitted, and hears from it when that changes (K03 LLD 3.1, step 5;
// contracts k04.registry.v1 and k04.events.v1).
package registry

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

const (
	// timeout bounds one question to K04. Everybody who waits for the answer halts then.
	timeout = 2 * time.Second
	// purpose is that of every question about an admission.
	purpose = "system.admissions"
	// operation is the only one of K04 that K03 calls.
	operation = "checkAdmission"
)

//go:embed generated/k04.registry.v1.json
var contractText []byte

// Contract is the contract of K04.
var Contract = contract.MustLoad(contractText)

// Provider describes K04 for the client that asks for admissions.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k04", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Registry asks K04 about admissions.
type Registry struct {
	calls *client.Client
}

// New returns a registry. The client is one for Provider.
func New(calls *client.Client) *Registry {
	return &Registry{calls}
}

// Check is a facts.Registry. K03 asks on its own account in the run of the question. Others may wait for
// the same answer, so the deadline of the call that asked first does not count.
func (r *Registry) Check(
	ctx context.Context, about facts.Registered,
) (facts.Admission, time.Duration, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Deadline, call.Purpose = nil, time.Time{}, purpose
	query := url.Values{"kind": {about.Kind}, "subject": {about.Subject}, "area": {string(about.Area)}}
	if !isName(call, query) {
		return facts.Admission{}, 0, nil
	}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var found struct {
		Admitted  bool      `json:"admitted"`
		Manifest  wire.Hash `json:"manifest_hash"`
		RiskClass string    `json:"risk_class"`
		Limits    struct {
			DataClasses []string `json:"data_classes"`
			Models      []string `json:"models"`
			ActionTypes []string `json:"action_types"`
			Ceiling     string   `json:"autonomy_ceiling"`
		} `json:"limits"`
		MaxAge int `json:"max_age"`
	}
	if _, err := r.calls.Call(ctx, operation, client.Input{Query: query}, &found); err != nil {
		return facts.Admission{}, 0, err
	}
	limits := found.Limits
	return facts.Admission{
		Admitted: found.Admitted, DataClasses: limits.DataClasses, Manifest: found.Manifest,
		RiskClass: found.RiskClass, Models: limits.Models, ActionTypes: limits.ActionTypes, Ceiling: limits.Ceiling,
	}, time.Duration(found.MaxAge) * time.Second, nil
}

// isName reports whether something can be registered under the subject of a question. What a crossing
// calls a model can be any text; K04 would refuse such a question instead of answering it.
func isName(call callctx.Call, query url.Values) bool {
	check, _ := Contract.Operation(operation)
	header := http.Header{}
	call.Write(header)
	var fault *contract.Fault
	return !errors.As(check.CheckParameters(nil, query, header), &fault) || !slices.Contains(fault.Fields, "subject")
}
