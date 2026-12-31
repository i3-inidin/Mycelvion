// Package api writes the report of a readiness check: as a document of the contract k18.readiness.v1 and as
// text for people.
package api

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

//go:embed generated/k18.readiness.v1.json
var readinessText []byte

// form is the contract of the document.
var form = contract.MustLoad(readinessText)

// document is a report as the contract describes it.
type document struct {
	Installation string           `json:"installation"`
	Run          wire.ID          `json:"run"`
	Program      string           `json:"program"`
	Started      wire.Timestamp   `json:"started"`
	Completed    wire.Timestamp   `json:"completed"`
	Result       readiness.Result `json:"result"`
	Items        []item           `json:"items"`
}

type item struct {
	ID       readiness.ID     `json:"id"`
	Title    string           `json:"title"`
	Result   readiness.Result `json:"result"`
	Steps    []int            `json:"steps,omitempty"`
	ToDo     string           `json:"to_do,omitzero"`
	Findings []finding        `json:"findings"`
}

type finding struct {
	Result  readiness.Result  `json:"result"`
	SeenBy  readiness.Witness `json:"seen_by"`
	Text    string            `json:"text"`
	Subject string            `json:"subject,omitzero"`
	Cause   string            `json:"cause,omitzero"`
}

// Document returns a report as a document, which is checked against the contract.
func Document(report readiness.Report) ([]byte, error) {
	made := document{
		Installation: report.Installation, Run: report.Run, Program: report.Program,
		Started: wire.At(report.Started), Completed: wire.At(report.Completed), Result: report.Result(),
	}
	for _, each := range report.Items {
		one := item{ID: each.ID, Title: each.Title, Result: each.Result(), Steps: each.Steps, ToDo: each.ToDo}
		for _, seen := range each.Findings {
			one.Findings = append(one.Findings, finding(seen))
		}
		made.Items = append(made.Items, one)
	}
	text, err := json.Marshal(made, json.Deterministic(true), jsontext.Multiline(true))
	if err != nil {
		return nil, fmt.Errorf("write the report: %w", err)
	}
	if err := form.CheckDocument(text); err != nil {
		return nil, fmt.Errorf("the report of this program: %w", err)
	}
	return append(text, '\n'), nil
}
