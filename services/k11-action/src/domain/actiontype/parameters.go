// Package actiontype knows the types of actions and brings the parameters of an action into the one
// form in which they are decided, shown, hashed and executed (K11 LLD 2).
package actiontype

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// attachments is the member of an action type that names contents which K11 adds.
const attachments = "attachments"

// Parameters are the parameters of one action in their normal form.
type Parameters struct {
	kind   *Type
	text   []byte
	values map[string]any
}

// JSON returns the normal form as canonical JSON (RFC 8785).
func (p Parameters) JSON() jsontext.Value {
	return bytes.Clone(p.text)
}

// Hash returns the hash that a decision, an approval and an action token are about.
func (p Parameters) Hash() wire.Hash {
	return wire.SHA256(p.text)
}

// ContentHash returns the hash of everything that leaves: the parameters and the bodies K11 adds to
// them, in the order of the content of the type and of the list they belong to.
func (p Parameters) ContentHash(bodies []wire.Hash) (wire.Hash, error) {
	text, err := wire.Canonical(struct {
		Parameters jsontext.Value `json:"params"`
		Bodies     []wire.Hash    `json:"bodies"`
	}{p.text, bodies})
	if err != nil {
		return "", fmt.Errorf("write the content for its hash: %w", err)
	}
	return wire.SHA256(text), nil
}

// Recipients returns every address the action reaches, once and in lower case, sorted: whoever writes
// an address in another way does not get a second allowance for it.
func (p Parameters) Recipients() []string {
	var found []string
	for _, member := range p.kind.recipients {
		list, _ := p.values[member].([]any)
		for _, each := range list {
			if address, ok := each.(string); ok {
				found = append(found, strings.ToLower(address))
			}
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// Attachments returns how many contents the action names that K11 has to add itself. The agent only knows
// where they are.
func (p Parameters) Attachments() int {
	list, _ := p.values[attachments].([]any)
	return len(list)
}

// Texts returns every text of the content, which detectors and guardians search: the members in the
// order of the type, and below them the order of the normal form. Where the type leaves an object to the
// agent, the names of its members are texts too, and so are numbers as the normal form writes them.
func (p Parameters) Texts() []string {
	var found []string
	for _, member := range p.kind.content {
		found = p.kind.shape.member(member).texts(p.values[member], found)
	}
	return found
}

// AmountCents returns the amount of money the action moves, 0 for a type without one.
func (p Parameters) AmountCents() int64 {
	if p.kind.amount == "" {
		return 0
	}
	return p.number(p.kind.amount)
}

// Quantities returns what the action adds to each limit of K16.
func (p Parameters) Quantities() map[string]int64 {
	found := make(map[string]int64, len(p.kind.limits))
	for limit, each := range p.kind.limits {
		found[limit] = each.number
		if each.member != "" {
			found[limit] = p.number(each.member)
		}
	}
	return found
}

// number returns a member that the type requires as an integer.
func (p Parameters) number(member string) int64 {
	value, _ := p.values[member].(float64)
	return int64(value)
}
