// Reading over the contract: as the components, and as someone outside with no certificate.

package main

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// shown is an entry as the contract returns it.
type shown struct {
	Epoch    uint64            `json:"epoch"`
	Sequence uint64            `json:"sequence"`
	Leaf     wire.Hash         `json:"leaf"`
	Source   string            `json:"source"`
	Fields   map[string]string `json:"fields"`
	Previous wire.Hash         `json:"previous"`
}

// three writes three entries of K05 in the run of the context, with keys that begin with a name.
func (a *acceptor) three(ctx context.Context, name string) []wire.EvidenceRef {
	a.t.Helper()
	written, err := a.writer("k05", nil).WriteAll(ctx, []evidence.Entry{
		question(name+"-a", "web"), question(name+"-b", "rest"), question(name+"-c", "teams"),
	})
	if err != nil {
		a.t.Fatal(err)
	}
	return written
}

func TestAComponentReadsOnlyWhatItHasWritten(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	written, own := unit.three(ctx, "first"), unit.client("k05", nil)
	second := client.Input{Path: map[string]string{"sequence": "1"}}
	var found shown
	if _, err := own.Call(ctx, "getEntry", second, &found); err != nil {
		t.Fatal(err)
	}
	if found.Epoch != 1 || found.Sequence != 1 || found.Leaf != written[1].Hash ||
		found.Previous != written[0].Hash || found.Source != "spiffe://test/k05" || found.Fields["channel"] != "rest" {
		t.Errorf("entry %+v", found)
	}
	claims := callctx.Token{Subject: person}
	call, _ := callctx.From(ctx)
	call.Token = &claims
	asPerson, cancel := callctx.With(t.Context(), call)
	defer cancel()
	other, signed := unit.client("k09", nil), unit.client("k01", unit.kernel.Issuer.Session(claims))
	run, later := url.Values{"run": {string(call.Run)}}, url.Values{"epoch": {"2"}}
	for name, test := range map[string]struct {
		ctx    context.Context
		caller *client.Client
		id     string
		input  client.Input
		code   string
	}{
		"entry of another component": {ctx, other, "getEntry", second, "k13.invalid.not_found"},
		"entry that is not there yet": {
			ctx, own, "getEntry", client.Input{Path: map[string]string{"sequence": "3"}}, "k13.invalid.not_found",
		},
		"entry of an epoch that is not there": {
			ctx, own, "getEntry", client.Input{Path: second.Path, Query: later}, "k13.invalid.not_found",
		},
		"search without a run":        {ctx, own, "searchEntries", client.Input{}, "k13.invalid.request"},
		"entry with a person's token": {asPerson, signed, "getEntry", second, "k13.unavailable.not_built"},
		"search with a person's token": {
			asPerson, signed, "searchEntries", client.Input{Query: run}, "k13.unavailable.not_built",
		},
		"tree without a checkpoint": {ctx, own, "treeHead", client.Input{}, "k13.forbidden.edge"},
	} {
		if _, err := test.caller.Call(test.ctx, test.id, test.input, nil); codeOf(err) != test.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestASearchFindsTheEntriesOfARun(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	written, own := unit.three(ctx, "first"), unit.client("k05", nil)
	unit.three(servicetest.Run(t), "second")
	call, _ := callctx.From(ctx)
	query := url.Values{"run": {string(call.Run)}, "limit": {"2"}}
	search := func(caller *client.Client) (found []shown, next string) {
		var page struct {
			Entries []shown `json:"entries"`
			Next    *uint64 `json:"next_after"`
		}
		if _, err := caller.Call(ctx, "searchEntries", client.Input{Query: query}, &page); err != nil {
			t.Fatal(err)
		}
		if page.Next != nil {
			next = strconv.FormatUint(*page.Next, 10)
		}
		return page.Entries, next
	}
	first, next := search(own)
	if len(first) != 2 || first[0].Leaf != written[0].Hash || first[1].Leaf != written[1].Hash || next != "1" {
		t.Errorf("first page %+v, next after %q", first, next)
	}
	query.Set("after", next)
	if second, next := search(own); len(second) != 1 || second[0].Leaf != written[2].Hash || next != "" {
		t.Errorf("second page %+v, next after %q", second, next)
	}
	query.Del("after")
	if foreign, _ := search(unit.client("k09", nil)); len(foreign) != 0 {
		t.Errorf("another component found %+v", foreign)
	}
}

func TestAnyoneCanCheckTheTree(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	written := unit.three(ctx, "first")
	var head struct {
		Epoch uint64    `json:"epoch"`
		Size  uint64    `json:"size"`
		Root  wire.Hash `json:"root"`
	}
	if _, err := unit.client("k13-checkpoint", nil).Call(ctx, "treeHead", client.Input{}, &head); err != nil {
		t.Fatal(err)
	}
	if head.Epoch != 1 || head.Size != 3 {
		t.Fatalf("tree %+v", head)
	}
	root, first, second := raw(t, head.Root), raw(t, written[0].Hash), raw(t, written[1].Hash)
	included := unit.proof("/v1/proofs/inclusion?sequence=1&size=3")
	if err := proof.VerifyInclusion(rfc6962.DefaultHasher, 1, 3, second, included, root); err != nil {
		t.Error(err)
	}
	// The root of a tree with one entry is the leaf of that entry.
	grown := unit.proof("/v1/proofs/consistency?from=1&to=3")
	if err := proof.VerifyConsistency(rfc6962.DefaultHasher, 1, 3, grown, first, root); err != nil {
		t.Error(err)
	}
}

// proof asks for a proof without a certificate.
func (a *acceptor) proof(path string) [][]byte {
	a.t.Helper()
	settings := a.kernel.Identity("k13-checkpoint").ClientTLS("k13")
	settings.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return new(tls.Certificate), nil
	}
	outside := http.Client{
		Transport: &http.Transport{TLSClientConfig: settings, DisableKeepAlives: true}, Timeout: patience,
	}
	response, err := outside.Get(a.Address() + path)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var answer struct {
		Hashes []wire.Hash `json:"hashes"`
	}
	if err := json.UnmarshalRead(response.Body, &answer); err != nil || response.StatusCode != http.StatusOK {
		a.t.Fatalf("%s: %s, %v", path, response.Status, err)
	}
	hashes := make([][]byte, len(answer.Hashes))
	for index, each := range answer.Hashes {
		hashes[index] = raw(a.t, each)
	}
	return hashes
}

// raw returns the bytes of a hash.
func raw(t *testing.T, hash wire.Hash) []byte {
	t.Helper()
	found, err := hash.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return found
}
