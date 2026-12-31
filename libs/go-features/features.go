// Package features knows which of the operator's switchable features are on (ADR-0028; K18 LLD part 2,
// 4.4 and 5). It asks K18 for the state, listens for changes and answers from memory. A state that is
// unknown or too old means off.
package features

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	purpose = "system.feature-state"
	timeout = 2 * time.Second
)

var (
	//go:embed generated/k18.features.v1.json
	switchesText []byte
	//go:embed generated/k18.events.v1.json
	eventsText []byte
	//go:embed generated/k18.feature-catalogue.v1.json
	catalogueText []byte
)

var (
	// Contract is the interface of K18 for the switches.
	Contract = contract.MustLoad(switchesText)
	// Events is the contract with the event k18.feature.
	Events = contract.MustLoad(eventsText)
	// Watched is the subject on which K18 tells changes. A unit that connects has it under watches in
	// its unit.json.
	Watched = transport.Follow{Provider: Events, Subject: "mycelvion.k18.operations"}
)

// Shipped returns the features of this release and, for each, the numbers of the components that
// enforce it.
func Shipped() (map[string][]string, error) {
	var file struct {
		Content struct {
			Features []struct {
				ID         string   `json:"id"`
				EnforcedBy []string `json:"enforced_by"`
			} `json:"features"`
		} `json:"content"`
	}
	if err := json.Unmarshal(catalogueText, &file); err != nil {
		return nil, fmt.Errorf("feature catalogue: %w", err)
	}
	shipped := map[string][]string{}
	for _, feature := range file.Content.Features {
		shipped[feature.ID] = feature.EnforcedBy
	}
	return shipped, nil
}

// Connect follows the features that the component enforces as long as the unit runs. A unit does its
// work without their state, because all of them are off then; the health report has the notice
// "features" until K18 answers.
func Connect(base *unit.Base, bus *events.Bus) (*Follower, error) {
	component, _, _ := strings.Cut(base.Name.Component, "-")
	provider := client.Provider{
		Workload: "k18-features", Address: base.Settings.Address("K18_FEATURES_ADDRESS"),
		Contract: Contract, Timeout: timeout,
	}
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	calls := client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, nil)
	follower, err := newFollower(component, question(calls, component), base.Catalogue, base.Log)
	if err != nil {
		return nil, err
	}
	if err := bus.Watch(Watched.Provider, Watched.Subject, follower.receive); err != nil {
		return nil, err
	}
	base.Go("features", follower.run)
	base.Health.AddNotice("features", follower.fault)
	return follower, nil
}

// question returns how K18 is asked for the state of a component's features.
func question(calls *client.Client, component string) func(ctx context.Context) (answer, error) {
	return func(ctx context.Context) (answer, error) {
		ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
		defer end()
		var received answer
		input := client.Input{Query: url.Values{"component": {component}}}
		_, err := calls.Call(ctx, "getFeatureState", input, &received)
		return received, err
	}
}
