// Package calls carries one decided call to one provider of models (K10 LLD 1.2). It knows neither a
// transport nor the interface of a provider: a family writes requests and reads answers, a way leads
// to the provider, and the credentials come from K18.
package calls

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strings"
)

// JSONSchema is the type of a Format that has a schema.
const JSONSchema = "json_schema"

// How a complete answer can end.
const (
	Stop          = "stop"
	Length        = "length"
	ToolCalls     = "tool_calls"
	ContentFilter = "content_filter"
)

// Target is where a call goes, as the gateway has it from the catalogue.
type Target struct {
	Provider string `json:"provider"`
	Family   string `json:"family"`
	Endpoint string `json:"endpoint"`
	// Program is the certificate name of the companion before a model server of the installation.
	Program string `json:"program"`
	// CredentialRef names the credential in K18. A model server may need none.
	CredentialRef string `json:"credential_ref"`
	// Model is the name of the model at the provider.
	Model string `json:"model"`
}

// ToolCall is an action that a model proposes, or has proposed before.
type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
}

var errCall = errors.New("a tool call has no name, or its arguments are not a JSON object")

// Whole returns a tool call if all of it is there. A tool without parameters gets no arguments, which is an
// empty object.
func Whole(id, name, arguments string) (ToolCall, error) {
	if arguments = strings.TrimSpace(arguments); arguments == "" {
		arguments = "{}"
	}
	var object map[string]jsontext.Value
	if err := json.Unmarshal([]byte(arguments), &object); err != nil || object == nil || id == "" || name == "" {
		return ToolCall{}, errCall
	}
	return ToolCall{ID: id, Name: name, Arguments: jsontext.Value(arguments)}, nil
}

// Message is one message of a conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// ToolCalls are what the model proposed with this message.
	ToolCalls []ToolCall `json:"tool_calls"`
	// ToolCallID names the proposal this message answers.
	ToolCallID string `json:"tool_call_id"`
}

// Tool is an action a model may propose. Parameters is the JSON Schema of its arguments.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  jsontext.Value `json:"parameters"`
}

// Format says in which form the answer has to come.
type Format struct {
	Type   string         `json:"type"`
	Schema jsontext.Value `json:"schema"`
}

// Generation is a call for text.
type Generation struct {
	Target          Target    `json:"target"`
	Messages        []Message `json:"messages"`
	Tools           []Tool    `json:"tools"`
	MaxOutputTokens int       `json:"max_output_tokens"`
	Temperature     *float64  `json:"temperature"`
	ResponseFormat  *Format   `json:"response_format"`
}

// Embedding is a call for vectors.
type Embedding struct {
	Target Target   `json:"target"`
	Inputs []string `json:"inputs"`
}

// Reranking is a call for scores: how well each document answers the query.
type Reranking struct {
	Target    Target   `json:"target"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
}

// Part is the next piece of an answer: some text or one complete tool call. A part with neither shows
// that the model is at work on a tool call.
type Part struct {
	Text     string
	ToolCall *ToolCall
}

// Tokens are the tokens of a call as the provider has counted them.
type Tokens struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// End is how a complete answer ended. Tokens are missing when the provider gave no numbers.
type End struct {
	FinishReason string  `json:"finish_reason"`
	Tokens       *Tokens `json:"tokens,omitzero"`
}

// Vectors is the answer of an embedding model: one vector for each input, in the order of the inputs.
type Vectors struct {
	Vectors [][]float32 `json:"vectors"`
	Tokens  *Tokens     `json:"tokens,omitzero"`
}

// Scores is the answer of a model that reads a query with each document: one score for each document, in
// the order of the documents.
type Scores struct {
	Scores []float64 `json:"scores"`
	Tokens *Tokens   `json:"tokens,omitzero"`
}

// Request is a call in the form of a family. Its path follows the endpoint of the provider.
type Request struct {
	Path   string
	Header map[string]string
	Body   []byte
}

// Family is one form of interface that providers have. It writes requests and reads answers, and it
// knows nothing of the way between the two. Its errors never repeat what a provider has sent.
type Family interface {
	// Credential returns the header that shows a credential to the provider.
	Credential(value string) (name, content string)
	// Generate writes the request for a stream of text.
	Generate(call Generation) (Request, error)
	// Embed writes the request for vectors.
	Embed(call Embedding) (Request, error)
	// Rerank writes the request for scores.
	Rerank(call Reranking) (Request, error)
	// ReadText hands on the parts of an answer in order and returns how it ended. An answer that the
	// provider has not completed is an error.
	ReadText(stream io.Reader, send func(Part) error) (End, error)
	// ReadVectors reads the vectors for a number of inputs.
	ReadVectors(answer io.Reader, inputs int) (Vectors, error)
	// ReadScores reads the scores for a number of documents.
	ReadScores(answer io.Reader, documents int) (Scores, error)
}

// errOnlyText refuses what an interface does not have.
var errOnlyText = errors.New("the interface has only text")

// OnlyText is the part of Family that is the same for every interface without vectors and scores.
type OnlyText struct{}

// Embed implements Family.
func (OnlyText) Embed(Embedding) (Request, error) { return Request{}, errOnlyText }

// Rerank implements Family.
func (OnlyText) Rerank(Reranking) (Request, error) { return Request{}, errOnlyText }

// ReadVectors implements Family.
func (OnlyText) ReadVectors(io.Reader, int) (Vectors, error) { return Vectors{}, errOnlyText }

// ReadScores implements Family.
func (OnlyText) ReadScores(io.Reader, int) (Scores, error) { return Scores{}, errOnlyText }

// Ways lead to the providers.
type Ways interface {
	// To returns the way to a target, or a problem when no call may go there.
	To(target Target) (Way, error)
}

// Way leads to one provider.
type Way interface {
	// Send carries a request to the provider and returns the answer as soon as the provider has
	// accepted the call. What the provider does not accept is a problem of the component.
	Send(ctx context.Context, request Request) (io.ReadCloser, error)
}

// Credentials are what the providers know us by.
type Credentials interface {
	// Value returns a credential, or a problem when there is none.
	Value(ctx context.Context, ref string) (string, error)
	// Refused tells that the provider did not take the value.
	Refused(ref string)
}
