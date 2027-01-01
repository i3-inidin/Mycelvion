// How an operator gives the platform its first models (K04 LLD 3, K10 LLD 5, K18 LLD part 3): somebody stores
// the credential, others admit the models, and somebody else puts them into the catalogue.

package checks

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	vaultContract = "k18.secrets.v1"

	// calling is the unit that calls providers, and seller the name of ours in the catalogue and of its
	// credential.
	calling = "k10-adapter"
	seller  = "stand-models"
	// home is the area of all people of the stand.
	home = "default"
)

// taken are the data classes of what the models may get. Content without a label is confidential.
var taken = []string{"public", "internal", "confidential"}

// product is a model as the catalogue of K10 describes it.
type product struct {
	ID           string         `json:"id"`
	Provider     string         `json:"provider"`
	Version      string         `json:"version"`
	Capabilities []string       `json:"capabilities"`
	Window       int            `json:"context_window"`
	Longest      int            `json:"max_output_tokens,omitzero"`
	Prices       map[string]int `json:"prices"`
	Classes      []string       `json:"data_classes_proposed"`
}

// products are the models that the stand buys.
var products = []product{
	{
		ID: outside.Reader, Provider: seller, Version: "1", Capabilities: []string{"text", "json-schema"},
		Window: 200000, Longest: 16384, Classes: taken,
		Prices: map[string]int{"input_per_mtok_cents": 100, "output_per_mtok_cents": 400},
	},
	{
		ID: outside.Embedder, Provider: seller, Version: "1", Capabilities: []string{"embedding"},
		Window: 8192, Prices: map[string]int{"input_per_mtok_cents": 10}, Classes: taken,
	},
}

// equip gives the area its models, unless an earlier check has. The rules come last, so an area with rules
// has everything.
func (c callers) equip(ctx context.Context) error {
	keeper, first := c.user(ctx, "secret-admins-1", vaultContract)
	owner, second := c.user(ctx, "registry-admins-1", registryContract)
	reviewer, third := c.user(ctx, "registry-admins-2", registryContract)
	buyer, fourth := c.user(ctx, "model-admins-1", catalogueContract)
	if err := errors.Join(first, second, third, fourth); err != nil {
		return err
	}
	var rules []struct {
		Task string `json:"task"`
	}
	err := buyer.call(ctx, "operations", "listRoutingRules", client.Input{}, &rules)
	if err != nil || len(rules) > 0 {
		return err
	}
	if err := c.pays(ctx, keeper); err != nil {
		return err
	}
	// The registry first: a model that K10 has asked about too early would wait for its next look.
	for _, each := range products {
		if err := c.admit(ctx, owner, reviewer, each); err != nil {
			return fmt.Errorf("the admission of %s: %w", each.ID, err)
		}
	}
	// The catalogue takes changes only right after a sign-in, and the steps before can have taken longer.
	if buyer, err = c.user(ctx, "model-admins-1", catalogueContract); err != nil {
		return err
	}
	return buyer.buys(ctx)
}

// pays stores the credential for the provider.
func (c callers) pays(ctx context.Context, keeper *user) error {
	credential, err := c.stand.ModelsCredential()
	if err != nil {
		return err
	}
	return keeper.call(ctx, "operations", "putSecretVersion", client.Input{
		Path: map[string]string{"owner": calling, "name": seller},
		Body: map[string]string{
			"kind": "api_key", "value": credential, "reason": "The stand buys its models from this provider.",
		},
	}, nil)
}

// admit registers a model and lets somebody else admit it for the area.
func (c callers) admit(ctx context.Context, owner, reviewer *user, model product) error {
	var entry, admission struct {
		ID wire.ID `json:"id"`
	}
	const version = "1.0.0"
	if err := owner.call(ctx, "operations", "registerEntry", single(map[string]any{
		"kind": "model", "name": model.ID, "area": home, "subject": model.ID, "owner": owner.id,
		"responsible": owner.id, "purpose": "answer-question", "risk_class": "minimal",
	}), &entry); err != nil {
		return err
	}
	described := single(map[string]any{"version": version, "manifest": map[string]any{
		"description": "A model of the stand", "provider": seller, "version": model.Version, "location": "eu",
		"data_classes": taken,
	}})
	described.Path = map[string]string{"entry": string(entry.ID)}
	if err := owner.call(ctx, "operations", "registerVersion", described, nil); err != nil {
		return err
	}
	if err := owner.call(ctx, "operations", "requestAdmission", single(map[string]any{
		"entry": entry.ID, "version": version, "area": home, "limits": map[string]any{"data_classes": taken},
	}), &admission); err != nil {
		return err
	}
	return reviewer.admits(ctx, admission.ID)
}

// buys puts the provider and its models into the catalogue. The area names a model for every task, because
// nobody has measured one yet (K10 LLD 3.2).
func (u *user) buys(ctx context.Context) error {
	const purpose = "operations"
	if err := u.call(ctx, purpose, "addProvider", single(map[string]any{
		"id": seller, "family": "openai-compatible", "endpoint": outside.ModelsAddress, "location": "eu",
		"no_training": true, "retention_days": 0, "credential_ref": "secret/" + calling + "/" + seller,
	}), nil); err != nil {
		return err
	}
	for _, each := range products {
		if err := u.call(ctx, purpose, "addModel", single(each), nil); err != nil {
			return fmt.Errorf("%s: %w", each.ID, err)
		}
	}
	var rules []map[string]string
	for _, each := range [][2]string{
		{"classify", outside.Reader}, {"answer", outside.Reader}, {"embed", outside.Embedder},
	} {
		rules = append(rules, map[string]string{"area": home, "task": each[0], "mode": "fixed:" + each[1]})
	}
	first := single(rules)
	first.Query = url.Values{"area": {home}}
	first.Header.Set("If-Match", `"0"`)
	return u.call(ctx, purpose, "replaceRoutingRules", first, nil)
}
