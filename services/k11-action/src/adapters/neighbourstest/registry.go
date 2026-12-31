// K04: it knows the tools that a test has admitted.

package neighbourstest

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/registry"
)

// Tool is a version of a tool with its admission.
type Tool struct {
	ID       string
	Version  string
	Area     wire.Area
	Manifest map[string]any
	// Limits are those of the admission.
	Limits map[string]any

	entry wire.ID
}

// MailGateway returns a tool that sends mails and keeps a log of them, admitted in an area. No guardian stands
// before it: the test installation has only one, and that is the one of the ERP system.
func MailGateway(area wire.Area) Tool {
	return Tool{
		ID: "mail-gateway", Version: "1.4.0", Area: area,
		Manifest: map[string]any{
			"description": "The mail server of the organisation", "protocol": "smtp",
			"endpoint": "smtp://mail.example.org:465", "tool_class": "B", "guardian": false,
			"action_types": []string{"mail.send"}, "outcome": map[string]any{
				"guarantee": "verifiable", "correlation_field": "Message-ID", "log_max_lag_s": 60,
			},
		},
		Limits: map[string]any{"action_types": []string{"mail.send"}, "autonomy_ceiling": "supervised"},
	}
}

// Registry is K04.
type Registry struct {
	neighbour

	kernel *trusttest.Kernel
	tools  []Tool
	// swapped is what getVersion answers instead of the manifest that was admitted.
	swapped map[string]any
}

// NewRegistry starts K04 without any tool.
func NewRegistry(t *testing.T, kernel *trusttest.Kernel) *Registry {
	t.Helper()
	made := &Registry{neighbour: newNeighbour(t, servicetest.Catalogue(t, "k04")), kernel: kernel}
	made.serve(kernel, registry.Contract, server.Handlers{
		"checkAdmission": made.checkAdmission, "getVersion": made.getVersion,
	})
	return made
}

// Admit admits a tool.
func (r *Registry) Admit(tool Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tool.entry = wire.NewID()
	r.tools = append(r.tools, tool)
}

// Swap lets K04 answer with another manifest than the one it has admitted.
func (r *Registry) Swap(manifest map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.swapped = manifest
}

// find returns the first tool that matches.
func (r *Registry) find(matches func(Tool) bool) (Tool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, each := range r.tools {
		if matches(each) {
			return each, true
		}
	}
	return Tool{}, false
}

// checkAdmission answers the operation of the same name.
func (r *Registry) checkAdmission(_ context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	found, known := r.find(func(each Tool) bool {
		return each.ID == query.Get("subject") && each.Version == query.Get("version") &&
			string(each.Area) == query.Get("area")
	})
	if !known || query.Get("kind") != "tool" || request.Call.Purpose != "system.admissions" {
		return server.JSON(http.StatusOK, map[string]any{"admitted": false, "state": "none", "max_age": 60}), nil
	}
	hash, err := hashOf(found.Manifest)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{
		"admitted": true, "state": "admitted", "entry": found.entry, "admission": wire.NewID(),
		"version": found.Version, "manifest_hash": hash, "limits": found.Limits, "max_age": 60,
	}), nil
}

// getVersion answers the operation of the same name.
func (r *Registry) getVersion(_ context.Context, request *server.Request) (*server.Answer, error) {
	found, known := r.find(func(each Tool) bool {
		return string(each.entry) == request.Path["entry"] && each.Version == request.Path["version"]
	})
	if !known {
		return nil, r.catalogue.New("invalid.not_found")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	manifest := found.Manifest
	if r.swapped != nil {
		manifest = r.swapped
	}
	hash, err := hashOf(manifest)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{
		"entry": found.entry, "version": found.Version, "manifest": manifest, "manifest_hash": hash,
		"origin": "human", "created": wire.Now(), "created_by": "p-01h2xcejqtf2nbrexx3vqjhp49",
	}), nil
}

// Revoke ends the admissions of a tool, and K04 tells everybody.
func (r *Registry) Revoke(carrier *eventstest.Transport, tool string) {
	r.t.Helper()
	r.mu.Lock()
	r.tools = slices.DeleteFunc(r.tools, func(each Tool) bool { return each.ID == tool })
	r.mu.Unlock()
	announce := func(ctx context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, registry.Events)
		if err != nil {
			return err
		}
		event, err := bus.New(wire.NewID(), "k04.admission.changed", map[string]any{
			"admission": wire.NewID(), "entry": wire.NewID(), "kind": "tool", "subject": tool, "version": "1.4.0",
			"area": "default", "state": "revoked", "valid_until": "2030-01-01", "evidence": proof,
		})
		if err != nil {
			return err
		}
		return base.Await(ctx, "k18-nats", func(ctx context.Context) error { return bus.Publish(ctx, event) })
	}
	if _, err := unittest.Run(r.t, r.kernel.Installation, "k04", carrier.Settings(), announce); err != nil {
		r.t.Fatal(err)
	}
}

// hashOf returns the hash of a manifest as K04 builds it.
func hashOf(manifest map[string]any) (wire.Hash, error) {
	text, err := wire.Canonical(manifest)
	return wire.SHA256(text), err
}
