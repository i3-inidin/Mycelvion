package main

import (
	"net/url"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// Whoever finds a computer that somebody has left alone can send nothing to a provider of their own. What takes
// something out of use works at any time.
func TestWhatOpensAWayOutNeedsAFreshSignIn(t *testing.T) {
	stage := start(t)
	stage.as("k01", administrator).add(
		[]catalogue.Provider{provider("example")}, []catalogue.Model{model("example/large", "example")})
	signedIn := time.Now().Add(-10 * time.Minute).Unix()
	tired := stage.with("k01", callctx.Token{Subject: administrator, Area: area, AuthTime: signedIn})
	stranger := stage.with("k01", callctx.Token{Subject: employee, Area: area, AuthTime: signedIn})

	rotated, sold := provider("example"), provider("example")
	rotated.CredentialRef, sold.State = "secret/k10-adapter/other", catalogue.Withdrawn
	wider, out := model("example/large", "example"), model("example/large", "example")
	wider.DataClasses, out.State = []string{"internal", "confidential", "restricted"}, catalogue.Withdrawn
	ofModel, ofProvider := map[string]string{"model": wider.ID}, map[string]string{"provider": sold.ID}
	const old = "k10.forbidden.sign_in_age"
	for _, step := range []struct {
		name, operation string
		by              *caller
		input           client.Input
		code            string
	}{
		{"a look", "listProviders", tired, client.Input{}, ""},
		{"a new provider", "addProvider", tired, client.Input{Header: fresh(), Body: provider("other")}, old},
		{"no right", "addProvider", stranger, client.Input{Header: fresh(), Body: sold}, "k10.forbidden.denied"},
		{"a new model", "addModel", tired, client.Input{Header: fresh(), Body: model("other", "example")}, old},
		{"another credential", "changeProvider", tired,
			client.Input{Path: ofProvider, Header: based(1), Body: rotated}, old},
		{"another data class", "changeModel", tired, client.Input{Path: ofModel, Header: based(1), Body: wider}, old},
		{"rules", "replaceRoutingRules", tired, client.Input{
			Query: url.Values{"area": {string(area)}}, Header: based(0), Body: []catalogue.Rule{},
		}, old},
		{"a model out of use", "changeModel", tired, client.Input{Path: ofModel, Header: based(1), Body: out}, ""},
		{"a model in use again", "changeModel", tired, client.Input{
			Path: ofModel, Header: based(2), Body: model("example/large", "example"),
		}, old},
		{"a provider out of use", "changeProvider", tired,
			client.Input{Path: ofProvider, Header: based(1), Body: sold}, ""},
	} {
		before := len(stage.Chain.Entries("system.refused"))
		if _, code := step.by.call(step.operation, step.input, nil); code != step.code {
			t.Errorf("%s: %q instead of %q", step.name, code, step.code)
		}
		if step.code == old && len(stage.Chain.Entries("system.refused")) != before+1 {
			t.Errorf("%s: the refusal is not in the evidence chain", step.name)
		}
	}
	if changes := stage.Chain.Entries("k10.catalogue"); len(changes) != 4 {
		t.Errorf("%d changes, expected two and two withdrawals", len(changes))
	}
}
