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
	Epoch    uint64         `json:"epoch"`
	Sequence uint64         `json:"sequence"`
	Leaf     wire.Hash      `json:"leaf"`
	Type     string         `json:"type"`
	Source   string         `json:"source"`
	Fields   map[string]any `json:"fields"`
	Previous wire.Hash      `json:"previous"`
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
	other, later := unit.client("k09", nil), url.Values{"epoch": {"2"}}
	ofType := url.Values{"type": {"f.question"}}
	for name, test := range map[string]struct {
		caller *client.Client
		id     string
		input  client.Input
		code   string
	}{
		"entry of another component": {other, "getEntry", second, "k13.invalid.not_found"},
		"entry that is not there yet": {
			own, "getEntry", client.Input{Path: map[string]string{"sequence": "3"}}, "k13.invalid.not_found",
		},
		"entry of an epoch that is not there": {
			own, "getEntry", client.Input{Path: second.Path, Query: later}, "k13.invalid.not_found",
		},
		"search for everything": {own, "searchEntries", client.Input{}, "k13.invalid.request"},
		"search for a type without a beginning": {
			own, "searchEntries", client.Input{Query: ofType}, "k13.invalid.request",
		},
		"tree without a checkpoint": {own, "treeHead", client.Input{}, "k13.forbidden.edge"},
		"beginning of the chain":    {own, "getBeginning", client.Input{}, "k13.forbidden.edge"},
	} {
		if _, err := test.caller.Call(ctx, test.id, test.input, nil); codeOf(err) != test.code {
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

// The units of a component share its data: after a restore each has to find what another one has written.
func TestTheUnitsOfAComponentSeeEachOther(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	passage := evidence.Entry{Type: "f.retrieval.evidence", Key: "a", Fields: map[string]any{"decision": "allowed"}}
	if _, err := unit.writer("k09-ingest", nil).Write(ctx, passage); err != nil {
		t.Fatal(err)
	}
	call, _ := callctx.From(ctx)
	ofRun := client.Input{Query: url.Values{"run": {string(call.Run)}}}
	for caller, expected := range map[string]int{"k09": 1, "k09-ingest": 1, "k09-library": 1, "k05": 0} {
		calls := unit.client(caller, nil)
		_, err := calls.Call(ctx, "getEntry", client.Input{Path: map[string]string{"sequence": "0"}}, nil)
		if found := err == nil; found != (expected == 1) {
			t.Errorf("%s: %v", caller, err)
		}
		var page struct {
			Entries []shown `json:"entries"`
		}
		if _, err := calls.Call(ctx, "searchEntries", ofRun, &page); err != nil || len(page.Entries) != expected {
			t.Errorf("%s finds %+v, %v", caller, page.Entries, err)
		}
	}
}

func TestAChainWithoutEntriesHasNoBeginning(t *testing.T) {
	_, err := start(t).client("k17", nil).Call(servicetest.Run(t), "getBeginning", client.Input{}, nil)
	if codeOf(err) != "k13.invalid.not_found" {
		t.Errorf("the beginning of an empty chain: %v", err)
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
