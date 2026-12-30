// Package knowledge asks K09 for evidence (contract k09.retrieval.v1). Every call carries the token of the
// person, so K09 releases only what the person may read.
package knowledge

import (
	"context"
	_ "embed"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/searching"
)

//go:embed generated/k09.retrieval.v1.json
var contractText []byte

// Contract is the interface of K09.
var Contract = contract.MustLoad(contractText)

// errSilent is the cause when K09 has asked its sources and none has answered.
var errSilent = errors.New("no source has answered")

// Provider describes K09 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k09", Address: address, Contract: Contract, Timeout: failures.Patience}
}

// Library is K09. It implements searching.Library.
type Library struct{ calls *client.Client }

// New returns K09 behind a client for Provider.
func New(calls *client.Client) *Library { return &Library{calls} }

// query is RetrievalRequest in the contract.
type query struct {
	Query    string   `json:"query"`
	Most     int      `json:"top_k"`
	Spaces   []string `json:"spaces,omitempty"`
	Deadline int64    `json:"deadline_ms"`
}

// result is RetrievalResult in the contract.
type result struct {
	Completeness string     `json:"completeness"`
	Missing      []string   `json:"missing_source_types"`
	Evidence     []evidence `json:"evidence"`
}

// evidence is Evidence in the contract.
type evidence struct {
	Passage wire.ID `json:"passage"`
	Text    string  `json:"text"`
	Anchor  struct {
		Object wire.ID `json:"object"`
	} `json:"anchor"`
	Title  string `json:"title"`
	Source struct {
		Standard string `json:"standard"`
		Link     string `json:"link"`
	} `json:"source"`
	Modified  wire.Timestamp   `json:"modified"`
	Route     string           `json:"route"`
	Class     string           `json:"data_class"`
	Statement *statement       `json:"statement"`
	Evidence  wire.EvidenceRef `json:"evidence"`
}

// statement is what the contract says about a statement that K09 keeps itself.
type statement struct {
	ID         wire.ID        `json:"id"`
	Status     answers.Status `json:"status"`
	ValidUntil wire.Timestamp `json:"valid_until"`
	Relations  []struct {
		Kind      passages.Kind `json:"kind"`
		Statement wire.ID       `json:"statement"`
	} `json:"relations"`
}

// passage returns the evidence as the domain knows it. A text of a source system is its own proof, so it
// counts as authoritative (K05 LLD 2.4).
func (e *evidence) passage() passages.Passage {
	found := passages.Passage{
		ID: e.Passage, Text: e.Text, Original: e.Anchor.Object, Title: e.Title,
		Source: e.Source.Standard, Link: e.Source.Link,
		Status: answers.Authoritative, Class: e.Class, Route: e.Route, Modified: e.Modified, Evidence: e.Evidence,
	}
	if e.Statement == nil {
		return found
	}
	found.Statement, found.Original = true, e.Statement.ID
	found.Status, found.ValidUntil = e.Statement.Status, e.Statement.ValidUntil
	for _, each := range e.Statement.Relations {
		found.Relations = append(found.Relations, passages.Relation(each))
	}
	return found
}

// Search implements searching.Library.
func (l *Library) Search(ctx context.Context, wish searching.Query) (searching.Result, error) {
	var found result
	input := client.Input{Body: query{wish.Text, wish.Most, wish.Spaces, wish.Time.Milliseconds()}}
	if _, err := l.calls.Call(ctx, "retrieve", input, &found); err != nil {
		return searching.Result{}, failures.Of(answers.Knowledge, err)
	}
	if found.Completeness != "complete" && found.Completeness != "partial" {
		return searching.Result{}, &answers.Failure{Part: answers.Knowledge, Cause: errSilent}
	}
	made := searching.Result{Complete: found.Completeness == "complete", Missing: found.Missing}
	for index := range found.Evidence {
		made.Passages = append(made.Passages, found.Evidence[index].passage())
	}
	return made, nil
}

// Passage implements searching.Library.
func (l *Library) Passage(ctx context.Context, id wire.ID) (*passages.Passage, error) {
	var found evidence
	input := client.Input{Path: map[string]string{"passage": string(id)}}
	_, err := l.calls.Call(ctx, "getPassage", input, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		// Gone, or not for this person any more. K09 does not say which.
		return nil, nil
	}
	if err != nil {
		return nil, failures.Of(answers.Knowledge, err)
	}
	passage := found.passage()
	return &passage, nil
}
