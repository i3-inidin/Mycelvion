// What an agent can read with a tool (K04 LLD 2.1). An agent gets these texts as they are admitted.

package manifest

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

const (
	// longestSchema is the most that the schema of one reading operation can have as canonical JSON, and
	// longestReads that of all reading operations of a tool. A model gets all of it with every question.
	longestSchema = 8 << 10
	longestReads  = 64 << 10
)

// reading is a reading operation of a tool (ReadingOperation in the contract).
type reading struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  jsontext.Value `json:"parameters"`
}

// tool returns what a tool declares, and refuses reading operations that an agent could not use.
func (c content) tool() (Manifest, error) {
	if err := checkReads(c.Reads); err != nil {
		return Manifest{}, err
	}
	return Manifest{Limits: limits.Limits{ActionTypes: orNone(c.ActionTypes), Autonomy: c.ceiling()}}, nil
}

// checkReads looks at what the contract cannot say about reading operations. Every error names the operation.
func checkReads(reads []reading) error {
	named := map[string]bool{}
	whole := 0
	for _, each := range reads {
		if named[each.Name] {
			return &Fault{Detail: "reads: " + each.Name + " is there twice"}
		}
		named[each.Name] = true
		if _, err := contract.ReadForm(string(each.Parameters)); err != nil {
			return &Fault{Detail: fmt.Sprintf("reads: parameters of %s: %v", each.Name, err)}
		}
		schema, err := size(each.Parameters)
		if err != nil {
			return err
		}
		if schema > longestSchema {
			return &Fault{Detail: fmt.Sprintf("reads: parameters of %s: %d bytes, and %d are possible",
				each.Name, schema, longestSchema)}
		}
		one, err := size(each)
		if err != nil {
			return err
		}
		if whole += one; whole > longestReads {
			return &Fault{Detail: fmt.Sprintf("reads: with %s they have more than %d bytes together",
				each.Name, longestReads)}
		}
	}
	return nil
}

// size returns how many bytes something has as canonical JSON.
func size(part any) (int, error) {
	text, err := wire.Canonical(part)
	if err != nil {
		return 0, fmt.Errorf("size of a reading operation: %w", err)
	}
	return len(text), nil
}
