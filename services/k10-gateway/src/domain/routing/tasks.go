// The task types: what they need from a model, how K10 chooses for them, and their limits (K10 LLD 3.1
// and 3.4).

package routing

import (
	"slices"
	"time"
)

// The modes that name no model.
const (
	best     = "best"
	cheapest = "cheapest"
)

const (
	text = "text"
	// bytesPerToken and tokensPerMessage make the estimate of K10, which knows no tokenizer.
	bytesPerToken, tokensPerMessage = 3, 8
)

// Limits bound the calls of a task type.
type Limits struct {
	// Part is the longest wait for the first part of an answer and for every later one. Whole is the
	// time for all attempts of a call together.
	Part, Whole time.Duration
	// Output is the longest answer in tokens if the caller names none.
	Output int
}

// kind describes a task type.
type kind struct {
	// capability is what a model has to be able to do, and mode how K10 chooses if nobody says.
	capability, mode string
	limits           Limits
}

var (
	usual = Limits{20 * time.Second, 2 * time.Minute, 4_096}
	// whole is for answers that come in one part.
	whole = Limits{Part: time.Minute, Whole: 2 * time.Minute}

	kinds = map[string]kind{
		"answer":     {text, best, usual},
		"summarise":  {text, best, usual},
		"extract":    {text, cheapest, usual},
		"classify":   {text, cheapest, Limits{20 * time.Second, 2 * time.Minute, 1_024}},
		"code":       {text, best, Limits{20 * time.Second, 2 * time.Minute, 8_192}},
		"reasoning":  {text, best, Limits{time.Minute, 2 * time.Minute, 16_384}},
		"research":   {text, best, Limits{time.Minute, 3 * time.Minute, 16_384}},
		"embed":      {"embedding", best, whole},
		"rerank":     {"rerank", best, whole},
		"image":      {"image-out", best, Limits{}},
		"transcribe": {"speech-in", best, Limits{}},
		"speak":      {"speech-out", best, Limits{}},
	}
)

// LimitsOf returns the limits of a task type.
func LimitsOf(task string) Limits { return kinds[task].limits }

// Longest returns the time of the longest call of any task type.
func Longest() (longest time.Duration) {
	for _, each := range kinds {
		longest = max(longest, each.limits.Whole)
	}
	return longest
}

// Tokens estimates the number of tokens of a text in some messages. It is rather too high, because the
// context window and the reservation depend on it.
func Tokens(bytes, messages int) int {
	return (bytes+bytesPerToken-1)/bytesPerToken + tokensPerMessage*messages
}

// window returns how many tokens the model has to hold at a time.
func (c Call) window() int {
	if c.Longest > 0 {
		return c.Longest
	}
	return c.Input + c.Output
}

// capabilities returns everything that a model must be able to do for the call.
func (c Call) capabilities() []string {
	if c.Task == "" {
		return c.Features
	}
	// The contract lets no other task type through; the name of an unknown one is a capability that no
	// model has.
	capability := c.Task
	if known, found := kinds[c.Task]; found {
		capability = known.capability
	}
	return append(slices.Clone(c.Features), capability)
}
