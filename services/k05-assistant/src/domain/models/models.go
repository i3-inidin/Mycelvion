// Package models has what the assistant asks of language models. K10 chooses the model and calls it; here
// is what the order says, and where in it every text has its place (K05 LLD 2.2).
package models

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Task is a task type of K10.
type Task string

// The task types that the assistant uses. Small and fast models classify, strong ones answer.
const (
	Classify  Task = "classify"
	Answer    Task = "answer"
	Summarise Task = "summarise"
)

// Instruction is what the assistant wants from a model. It is a constant of the program: nothing that
// came from outside is ever put into one.
type Instruction string

// Text is something that a model may read and that tells it nothing to do: a passage of a source,
// an earlier answer, a claim to be checked. K10 marks it as data.
type Text struct {
	Text string
	// Passage and Evidence name a passage that K09 released.
	Passage  wire.ID
	Evidence wire.EvidenceRef
}

// Order is one task for a model.
type Order struct {
	Task Task
	// Class is the highest data class of everything in the order.
	Class       string
	Instruction Instruction
	// Request has the words of the person, as one JSON document.
	Request any
	// Material is everything that others have written, or that was made from it.
	Material []Text
	// Form is that of the answer.
	Form *contract.Form
	// Tokens bounds the answer.
	Tokens int
}

// Models gives orders to models. An error is answers.ErrNoModel, an answers.Failure, or a refusal that
// concerns the person or this component.
type Models interface {
	// Ask reads the answer to an order into a value.
	Ask(ctx context.Context, order Order, into any) error
	// Listen gives take the answer piece by piece while the model writes it. The answer counts only when
	// Listen has returned without an error.
	Listen(ctx context.Context, order Order, take func(text string) error) error
}
