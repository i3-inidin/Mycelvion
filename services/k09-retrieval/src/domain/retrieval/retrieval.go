// Package retrieval answers questions with passages and gives out only what the person behind the
// question may read (K09 LLD 4). An index is only a hint: the metadata say what exists, and K03 decides
// who may read it.
package retrieval

import (
	"context"
	"log/slog"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Records are the metadata. What they do not know is missing in their answers.
type Records interface {
	// Read shows the metadata of one moment, however long the work takes.
	Read(ctx context.Context, work func(ctx context.Context) error) error

	Partition(ctx context.Context, area wire.Area) (knowledge.Partition, error)
	Sources(ctx context.Context, area wire.Area) ([]knowledge.Source, error)
	Syncs(ctx context.Context, area wire.Area) (map[wire.ID]knowledge.Sync, error)
	Passages(
		ctx context.Context, in knowledge.Partition, ids []wire.ID,
	) (map[wire.ID]knowledge.KnownPassage, error)
	// Items returns those of the objects that are not deleted.
	Items(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error)
	LastRights(ctx context.Context, objects []wire.ID) (map[wire.ID]knowledge.Rights, error)
	Revision(ctx context.Context, object wire.ID, number int) (*knowledge.Revision, error)
	// Watermark returns the number of the last deletion.
	Watermark(ctx context.Context) (int64, error)

	Spaces(ctx context.Context, area wire.Area) ([]knowledge.Space, error)
	Statements(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Statement, error)
	// NewestStatements returns the IDs of statements that have a text, the newest first.
	NewestStatements(ctx context.Context, wanted knowledge.Selection) ([]wire.ID, error)
	// Marks returns what decides the data class of these objects and the trust in them, also of deleted ones.
	Marks(ctx context.Context, objects []wire.ID) (map[wire.ID]knowledge.Mark, error)
}

// Index finds passages by their words.
type Index interface {
	Search(ctx context.Context, in knowledge.Partition, wanted knowledge.Question) ([]knowledge.Entry, error)
	// Get returns a passage whatever its state, or nil.
	Get(ctx context.Context, in knowledge.Partition, passage wire.ID) (*knowledge.Entry, error)
}

// Vectors finds passages by what they mean.
type Vectors interface {
	Search(ctx context.Context, in knowledge.Partition, wanted knowledge.Question) ([]knowledge.Entry, error)
}

// Models makes vectors of texts, on behalf of the person behind the call.
type Models interface {
	Embed(ctx context.Context, model, class string, texts []string) (*knowledge.Vectors, error)
}

// Originals opens what is sealed.
type Originals interface {
	Content(ctx context.Context, revision *knowledge.Revision) ([]byte, error)
	Description(ctx context.Context, revision *knowledge.Revision) (knowledge.Description, error)
}

// Texts opens the texts of statements.
type Texts interface {
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Rights asks K03 about the person behind the call.
type Rights interface {
	DecideAll(ctx context.Context, action string, resources []decision.Resource) (decision.Batch, error)
}

// Chain is the evidence chain.
type Chain interface {
	// WriteAll writes all entries or none.
	WriteAll(ctx context.Context, entries []evidence.Entry) ([]wire.EvidenceRef, error)
}

// Classes has the current catalogues of K03.
type Classes interface {
	Catalogue() (*catalogue.Catalogue, error)
}

// Service answers questions.
type Service struct {
	Records   Records
	Index     Index
	Vectors   Vectors
	Models    Models
	Originals Originals
	Texts     Texts
	Rights    Rights
	Chain     Chain
	Classes   Classes
	Problems  *problem.Catalogue
	Log       *slog.Logger
}

// Reader is what the token of a person says about their questions. K03 knows the rest.
type Reader struct {
	Area wire.Area
	// Spaces are the knowledge spaces to which the token is limited; nil means the whole area.
	Spaces []string
}

// Mode says where a question looks.
type Mode string

// The modes of k09.retrieval.v1.
const (
	Auto      Mode = "auto"
	OnlyIndex Mode = "index"
	OnlyLive  Mode = "live"
)

// Question is what somebody wants to know. The JSON names are those of k09.retrieval.v1.
type Question struct {
	Words string `json:"query"`
	// Limit is the largest number of passages in the answer.
	Limit int  `json:"top_k"`
	Mode  Mode `json:"mode"`
	// Spaces and Languages narrow the question, unless they are empty.
	Spaces         []string `json:"spaces"`
	Languages      []string `json:"languages"`
	OnlyStatements bool     `json:"statements_only"`
	// MinStatus leaves out statements that are worth less; empty means that all in force count.
	MinStatus knowledge.Status `json:"min_status"`
	// Deadline is how many milliseconds indexes and sources have for their answers.
	Deadline int `json:"deadline_ms"`
}

// NewQuestion returns a question with what applies when somebody says nothing else.
func NewQuestion() Question {
	return Question{Limit: 10, Mode: Auto, Deadline: 2000}
}

// Completeness says whether every source had its part in an answer.
type Completeness string

// The values of k09.retrieval.v1.
const (
	Complete    Completeness = "complete"
	Partial     Completeness = "partial"
	Unavailable Completeness = "unavailable"
)

// Result is the answer to a question. It says nothing about what was found but may not be read. The JSON
// names are those of k09.retrieval.v1, here and below.
type Result struct {
	Snapshot     Snapshot     `json:"snapshot"`
	Completeness Completeness `json:"completeness"`
	// Missing are the standards of the sources that did not answer; only with Partial.
	Missing []string `json:"missing_source_types,omitzero"`
	// Searched says how the indexes were searched. It is empty when none was.
	Searched string `json:"mode,omitzero"`
	// Evidence has the best passage first.
	Evidence []Evidence `json:"evidence"`
}

// Snapshot is the state of the knowledge that an answer is about.
type Snapshot struct {
	Generation int   `json:"index_generation"`
	Watermark  int64 `json:"deletion_watermark"`
	// Policy is the version of the policies; only together with evidence.
	Policy string `json:"policy_version,omitzero"`
}

// Evidence is a passage that the person may read, with everything that leads back to it. A statement is a
// passage of its own.
type Evidence struct {
	Passage       wire.ID          `json:"passage"`
	Text          string           `json:"text"`
	Anchor        Anchor           `json:"anchor"`
	Title         string           `json:"title,omitzero"`
	Source        Origin           `json:"source"`
	Modified      wire.Timestamp   `json:"modified"`
	Language      string           `json:"language,omitzero"`
	Route         string           `json:"route"`
	DataClass     string           `json:"data_class"`
	RightsVersion int              `json:"rights_version,omitzero"`
	RightsCheck   string           `json:"rights_check"`
	Statement     *Worth           `json:"statement,omitzero"`
	Score         float64          `json:"score,omitzero"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// Anchor is the place of a passage.
type Anchor struct {
	Object   wire.ID `json:"object"`
	Revision int     `json:"revision"`
	Start    int     `json:"start"`
	End      int     `json:"end"`
	Page     int     `json:"page,omitzero"`
	Path     string  `json:"path,omitzero"`
}

// Worth is what a reader needs to weigh a statement against other evidence.
type Worth struct {
	ID         wire.ID              `json:"id"`
	Status     knowledge.Status     `json:"status"`
	Origin     string               `json:"origin"`
	Created    wire.Timestamp       `json:"created"`
	ValidFrom  wire.Timestamp       `json:"valid_from,omitzero"`
	ValidUntil wire.Timestamp       `json:"valid_until,omitzero"`
	Relations  []knowledge.Relation `json:"relations"`
	Review     *Reviewer            `json:"second_review,omitzero"`
}

// Reviewer is the second person who has decided about a statement last.
type Reviewer struct {
	By wire.Pseudonym `json:"by"`
	At wire.Timestamp `json:"at"`
}

// Origin is where a passage comes from. A statement has no source.
type Origin struct {
	ID       wire.ID         `json:"id,omitzero"`
	Standard string          `json:"standard"`
	Link     string          `json:"link,omitzero"`
	Trust    knowledge.Trust `json:"trust"`
}

// Statement is a statement as somebody gets it who may read it.
type Statement struct {
	ID         wire.ID              `json:"id"`
	Area       wire.Area            `json:"area"`
	Space      string               `json:"space"`
	Status     knowledge.Status     `json:"status"`
	Origin     string               `json:"origin"`
	Text       string               `json:"text"`
	Language   string               `json:"language,omitzero"`
	Sources    []wire.ID            `json:"sources"`
	Owners     []wire.Pseudonym     `json:"owners"`
	ValidFrom  wire.Timestamp       `json:"valid_from,omitzero"`
	ValidUntil wire.Timestamp       `json:"valid_until,omitzero"`
	Relations  []knowledge.Relation `json:"relations"`
	Scope      []string             `json:"scope,omitzero"`
	DataClass  string               `json:"data_class"`
	Review     *Review              `json:"second_review,omitzero"`
	Created    wire.Timestamp       `json:"created"`
	Evidence   wire.EvidenceRef     `json:"evidence"`
}

// Review is what a second person has decided about a statement.
type Review struct {
	By            wire.Pseudonym `json:"by"`
	At            wire.Timestamp `json:"at"`
	Justification string         `json:"justification"`
}

// Original is the content of a revision as its source had it.
type Original struct {
	Content   []byte
	Hash      wire.Hash
	MediaType string
}
