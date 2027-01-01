// What goes to an adapter and what comes back, in the forms of k11.tool.v1.

package tools

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// connection says how an adapter reaches a tool.
type connection struct {
	Tool              string `json:"tool"`
	Version           string `json:"version"`
	Endpoint          string `json:"endpoint"`
	Guardian          string `json:"guardian,omitzero"`
	IdempotencyHeader string `json:"idempotency_header,omitzero"`
	CorrelationField  string `json:"correlation_field,omitzero"`
}

// to returns the connection for a way.
func to(way installation.Way) connection {
	return connection{
		Tool: way.Tool, Version: way.Version, Endpoint: way.Endpoint, Guardian: way.Guardian,
		IdempotencyHeader: way.IdempotencyHeader, CorrelationField: way.CorrelationField,
	}
}

// question asks whether an action could be sent now.
type question struct {
	Connection connection     `json:"connection"`
	Action     string         `json:"action"`
	Target     string         `json:"target"`
	Resource   string         `json:"resource,omitzero"`
	Parameters jsontext.Value `json:"parameters"`
}

// action is one action.
type action struct {
	Execution   wire.ID        `json:"execution"`
	Connection  connection     `json:"connection"`
	Action      string         `json:"action"`
	Mode        string         `json:"mode"`
	Target      string         `json:"target"`
	Resource    string         `json:"resource,omitzero"`
	Parameters  jsontext.Value `json:"parameters"`
	Token       string         `json:"token,omitzero"`
	Receipt     string         `json:"receipt,omitzero"`
	Correlation wire.ID        `json:"correlation"`
	Key         string         `json:"idempotency_key"`
}

// contentOf returns what an adapter gets of a shipment.
func contentOf(sent execution.Shipment) (action, error) {
	content := action{
		Execution: sent.Execution, Connection: to(sent.Way), Action: sent.Action, Mode: sent.Mode,
		Target: sent.Target, Resource: sent.Resource, Parameters: sent.Parameters, Token: sent.Token,
		Correlation: sent.Correlation, Key: sent.Key,
	}
	if sent.Receipt != nil {
		var err error
		if content.Receipt, err = sent.Receipt.HeaderForm(); err != nil {
			return action{}, fmt.Errorf("write a receipt for a header: %w", err)
		}
	}
	return content, nil
}

// outcome is what an adapter says. What it says about a guardian counts only when the guardian says it itself
// (K11 LLD 4), so K11 does not read it here.
type outcome struct {
	State     string `json:"state"`
	Reference string `json:"target_ref"`
	Status    string `json:"status"`
}
