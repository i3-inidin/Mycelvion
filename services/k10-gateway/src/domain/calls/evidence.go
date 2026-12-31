// What became of a call, as the evidence chain keeps it (K10 LLD 3.6).

package calls

import (
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// Result says how a call ended at one provider.
type Result string

const (
	// handedOver is the entry before a provider gets the call. Every other result but refused is the end of
	// one that has this result.
	handedOver Result = "sent"

	complete Result = "complete"
	// broken is an answer that broke off, failed a call without an answer.
	broken Result = "broken"
	failed Result = "failed"
	// stopped is a call that a halt, the caller or a time limit has ended.
	stopped Result = "stopped"
	// refused stands for a call that no model may or can take. No provider has got it.
	refused Result = "refused"
)

// maxNamed is the number of models that the list of an entry can name.
const maxNamed = 200

// Entry has the fields of f.model. It has hashes, never content.
type Entry struct {
	Model     string `json:"model,omitzero"`
	Provider  string `json:"provider,omitzero"`
	Task      string `json:"task"`
	DataClass string `json:"data_class"`
	Rules     string `json:"routing_rule"`
	Result    Result `json:"result"`
	// RefersTo is the reference to the entry that an end belongs to.
	RefersTo string `json:"refers_to,omitzero"`
	// Reason is the code of the error, unless the result is sent or complete.
	Reason    string   `json:"reason,omitzero"`
	LeftOut   []string `json:"left_out,omitzero"`
	TokensIn  int      `json:"tokens_in,omitzero"`
	TokensOut int      `json:"tokens_out,omitzero"`
	Estimated bool     `json:"estimated,omitzero"`
	// Cents is missing when the call has cost nothing because there was no answer.
	Cents     *float64  `json:"cost_cents,omitzero"`
	Masked    bool      `json:"masked,omitzero"`
	Fallbacks int       `json:"fallbacks,omitzero"`
	Prompt    wire.Hash `json:"prompt_hash"`
	// Sent stands for what the provider gets; only the entry before the call has it.
	Sent   wire.Hash `json:"sent_hash,omitzero"`
	Output wire.Hash `json:"output_hash,omitzero"`
}

// names returns the models that were left out with their reasons. When there are too many for the
// entry, the last place says how many are missing.
func names(left []routing.LeftOut) []string {
	var named []string
	for index, each := range left {
		if len(left) > maxNamed && index == maxNamed-1 {
			return append(named, fmt.Sprintf("more:%d", len(left)-index))
		}
		named = append(named, each.Reason+":"+each.Model)
	}
	return named
}
