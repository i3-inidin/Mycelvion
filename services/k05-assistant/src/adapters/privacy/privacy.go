// Package privacy asks K17, which leads what the law asks for about the data of people (contract
// k17.privacy.v1).
package privacy

import (
	"context"
	_ "embed"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Purpose is that of every call to K17, and of all work on data requests.
	Purpose = "system.data-requests"
	// holder is the name of K05 among the holders of personal data (K17 LLD 2).
	holder = "k05"
	// timeout bounds a question to K17. A person who deletes a conversation waits for it.
	timeout = 2 * time.Second
)

//go:embed generated/k17.privacy.v1.json
var contractText []byte

// Contract is the interface of K17.
var Contract = contract.MustLoad(contractText)

// Provider describes K17 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k17", Address: address, Contract: Contract, Timeout: timeout}
}

// Office is K17.
type Office struct{ calls *client.Client }

// New returns K17 behind a client for Provider.
func New(calls *client.Client) *Office { return &Office{calls} }

// Cover reports whether a legal hold keeps what K05 has about a person (K17 LLD 3.1).
func (o *Office) Cover(ctx context.Context, person wire.Pseudonym) (bool, error) {
	ctx, cancel := account(ctx)
	defer cancel()
	var active []struct {
		Holders []string `json:"holders"`
	}
	input := client.Input{Query: url.Values{"pseudonym": {string(person)}}}
	if _, err := o.calls.Call(ctx, "checkLegalHolds", input, &active); err != nil {
		return false, err
	}
	for _, hold := range active {
		if slices.Contains(hold.Holders, holder) {
			return true, nil
		}
	}
	return false, nil
}

// account returns the context of a call that K05 makes for itself, in the run of its work: K17 decides
// by the certificate, not by the person whose request led here.
func account(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Purpose, call.Token = Purpose, nil
	return callctx.With(ctx, call)
}
