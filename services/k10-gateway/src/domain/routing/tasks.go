// The task types and what they need from a model (K10 LLD 3.1).

package routing

import "slices"

const text = "text"

// needed is the capability that a task type needs.
var needed = map[string]string{
	"answer": text, "summarise": text, "extract": text, "classify": text, "code": text, "reasoning": text,
	"research": text, "image": "image-out", "embed": "embedding", "rerank": "rerank",
	"transcribe": "speech-in", "speak": "speech-out",
}

// capabilities returns everything that a model must be able to do for the call.
func (c Call) capabilities() []string {
	if c.Task == "" {
		return c.Features
	}
	// The contract lets no other task type through; the name of an unknown one is a capability that no
	// model has.
	capability, known := needed[c.Task]
	if !known {
		capability = c.Task
	}
	return append(slices.Clone(c.Features), capability)
}
