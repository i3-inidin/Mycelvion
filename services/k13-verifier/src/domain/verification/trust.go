// What the reader knows from somewhere else: the keys of the installation, and checkpoints that it gave
// away earlier.

package verification

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// known is a checkpoint that the reader has.
type known struct {
	name  string
	of    checkpoint.Checkpoint
	found bool
}

// ParseKeys reads the keys of a JSON Web Key Set, as K18 publishes it and as a package has it.
func ParseKeys(text []byte) ([]jose.PublicKey, error) {
	var set struct {
		Keys []jose.PublicKey `json:"keys"`
	}
	if err := json.Unmarshal(text, &set); err != nil {
		return nil, fmt.Errorf("read a key set: %w", err)
	}
	if len(set.Keys) == 0 {
		return nil, errors.New("the key set has no key")
	}
	if _, err := jose.NewKeySet(set.Keys...); err != nil {
		return nil, err
	}
	return set.Keys, nil
}

// compareKeys looks for the keys of the package among those of the reader.
func (c *check) compareKeys() {
	trusted := map[string]bool{}
	for _, key := range c.trust.Keys {
		trusted[key.Thumbprint()] = true
	}
	for _, key := range c.keys {
		named := Key{key.KeyID, string(key.Algorithm), key.Thumbprint()}
		c.report.Keys = append(c.report.Keys, named)
		if c.trust.Keys != nil && !trusted[named.Thumbprint] {
			c.report.Faults.add("the key %s is not among the keys you have named", named.Name)
		}
	}
}

// openKnown reads the checkpoints of the reader.
func (c *check) openKnown() {
	first := checkpoint.Origin(c.report.Package.Installation, 1)
	for _, name := range slices.Sorted(maps.Keys(c.trust.Checkpoints)) {
		note := c.trust.Checkpoints[name]
		origin, _, _ := strings.Cut(string(note), "\n")
		of, err := checkpoint.Open(note, origin, c.keys...)
		if err == nil && origin != first && !strings.HasPrefix(origin, first+"/") {
			err = fmt.Errorf("it is about the tree %.200q of another installation", origin)
		}
		if err != nil {
			c.report.Faults.add("%s: %v", name, err)
			continue
		}
		c.known = append(c.known, &known{name: name, of: of})
	}
}

// compare compares a checkpoint of the package with those of the reader.
func (c *check) compare(place string, said checkpoint.Checkpoint) {
	for _, each := range c.known {
		if each.of.Origin != said.Origin || each.of.Size != said.Size {
			continue
		}
		each.found = true
		if each.of.Root != said.Root {
			c.report.Faults.add("%s: the one in %s has another root. The installation has signed two histories",
				place, each.name)
		}
	}
}

// lookForKnown says which checkpoints of the reader the package does not lead to.
func (c *check) lookForKnown() {
	for _, each := range c.known {
		if !each.found {
			c.report.Faults.add("%s: the package has no checkpoint of %s with %d entries. Entries were cut off, or "+
				"the package is older or has to be made again with this one", each.name, each.of.Origin, each.of.Size)
		}
	}
}
