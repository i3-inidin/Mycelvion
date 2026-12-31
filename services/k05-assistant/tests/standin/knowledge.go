// Stand-in for K09: a test says what is there and what a search finds.

package standin

import (
	"context"
	_ "embed"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
)

//go:embed generated/k09.errors.v1.json
var knowledgeErrors []byte

// Passage is a passage as K09 releases it.
type Passage struct {
	ID        wire.ID          `json:"passage"`
	Text      string           `json:"text"`
	Anchor    Anchor           `json:"anchor"`
	Title     string           `json:"title,omitzero"`
	Source    Source           `json:"source"`
	Modified  wire.Timestamp   `json:"modified,omitzero"`
	Route     string           `json:"route"`
	Class     string           `json:"data_class"`
	Statement *Statement       `json:"statement,omitzero"`
	Evidence  wire.EvidenceRef `json:"evidence"`
}

// Anchor is where a passage is from.
type Anchor struct {
	Object   wire.ID `json:"object"`
	Revision int     `json:"revision"`
}

// Source is the source of a passage.
type Source struct {
	Standard string `json:"standard"`
	Link     string `json:"link,omitzero"`
	Trust    string `json:"trust"`
}

// Statement is what K09 knows about a statement of its own.
type Statement struct {
	ID         wire.ID        `json:"id"`
	Status     string         `json:"status"`
	Origin     string         `json:"origin"`
	Created    wire.Timestamp `json:"created"`
	ValidUntil wire.Timestamp `json:"valid_until,omitzero"`
	Relations  []Relation     `json:"relations,omitempty"`
}

// Relation leads to another statement.
type Relation struct {
	Kind      string  `json:"kind"`
	Statement wire.ID `json:"statement"`
}

// Original returns a passage of a document in a source system.
func Original(text string) Passage {
	return Passage{
		ID: wire.NewID(), Text: text, Anchor: Anchor{wire.NewID(), 1}, Title: "Travel policy", Route: "index",
		Source: Source{"graph", "https://documents.example/travel", "internal"}, Class: "internal",
		Modified: wire.Now(), Evidence: wire.EvidenceRef{Sequence: 2, Hash: wire.SHA256([]byte(text))},
	}
}

// Kept returns a passage of a statement that K09 keeps itself, with a status.
func Kept(status, text string) Passage {
	made := Original(text)
	made.Source = Source{Standard: "statement", Trust: "internal"}
	made.Statement = &Statement{ID: made.Anchor.Object, Status: status, Origin: "human", Created: wire.Now()}
	return made
}

// Search is a search that came in.
type Search struct {
	Subject wire.Pseudonym `json:"-"`
	Purpose string         `json:"-"`

	Query  string   `json:"query"`
	Most   int      `json:"top_k"`
	Spaces []string `json:"spaces"`
	Time   int      `json:"deadline_ms"`
}

// Hits is what a search finds.
type Hits struct {
	Passages []Passage
	// Completeness is that of the contract; empty means complete. Missing has the kinds of sources that
	// did not answer.
	Completeness string
	Missing      []string
	// Reason is the error in place of an answer, e.g. halted.provider.
	Reason string
	// Wait holds the answer back until it is closed.
	Wait <-chan struct{}
}

// Knowledge stands in for K09.
type Knowledge struct {
	// Address is where the stand-in listens.
	Address string
	// Errors has every error that K09 can return.
	Errors *problem.Catalogue

	mu       sync.Mutex
	find     func(Search) Hits
	released []Passage
	searches []Search
	gone     []deletion
	states   map[wire.ID]string
	blank    bool
	distort  func([]Reference) []Reference
	failure  string
}

// StartKnowledge starts a K09 that has nothing. Every search finds everything the test releases.
func StartKnowledge(t *testing.T, kernel *trusttest.Kernel) *Knowledge {
	t.Helper()
	made := &Knowledge{Errors: problem.MustLoad("k09", knowledgeErrors)}
	made.Address = kernel.Serve("k09", server.Settings{
		Catalogue: made.Errors, Verifier: kernel.Issuer.Verifier("k09"),
		Provided: []server.Provided{{Contract: knowledge.Contract, Handlers: server.Handlers{
			"retrieve": made.retrieve, "getPassage": made.getPassage, "listDeletions": made.listDeletions,
			"checkReferences": made.checkReferences,
		}}},
	})
	return made
}

// Release makes passages readable.
func (k *Knowledge) Release(released ...Passage) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.released = append(k.released, released...)
}

// Withdraw takes a passage away again.
func (k *Knowledge) Withdraw(id wire.ID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.released = slices.DeleteFunc(k.released, func(passage Passage) bool { return passage.ID == id })
}

// Find says what searches find from now on.
func (k *Knowledge) Find(find func(Search) Hits) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.find = find
}

// Fail lets every call fail with a reason such as halted.provider; an empty one ends that.
func (k *Knowledge) Fail(reason string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.failure = reason
}

// Searches returns the searches so far.
func (k *Knowledge) Searches() []Search {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.searches)
}

// retrieve answers the operation of the same name.
func (k *Knowledge) retrieve(ctx context.Context, request *server.Request) (*server.Answer, error) {
	search := Search{Subject: request.Call.Token.Subject, Purpose: request.Call.Purpose}
	if err := request.Decode(&search); err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.searches = append(k.searches, search)
	hits, find := Hits{Passages: slices.Clone(k.released), Reason: k.failure}, k.find
	k.mu.Unlock()
	if find != nil && hits.Reason == "" {
		hits = find(search)
	}
	if hits.Wait != nil {
		select {
		case <-hits.Wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if hits.Reason != "" {
		return nil, k.Errors.New(hits.Reason)
	}
	if hits.Completeness == "" {
		hits.Completeness = "complete"
	}
	found := map[string]any{
		"snapshot":     map[string]any{"index_generation": 1, "deletion_watermark": 0, "policy_version": "test-1"},
		"completeness": hits.Completeness, "evidence": append([]Passage{}, hits.Passages...),
	}
	if len(hits.Missing) > 0 {
		found["missing_source_types"] = hits.Missing
	}
	return server.JSON(http.StatusOK, found), nil
}

// getPassage answers the operation of the same name.
func (k *Knowledge) getPassage(_ context.Context, request *server.Request) (*server.Answer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failure != "" {
		return nil, k.Errors.New(k.failure)
	}
	for _, passage := range k.released {
		if passage.ID == wire.ID(request.Path["passage"]) {
			return server.JSON(http.StatusOK, passage), nil
		}
	}
	return nil, k.Errors.New("invalid.not_found")
}
