// Types of the evidence chain (contract k13.event-types.v1): who writes an entry and which fields it
// has. Writers check an entry with them before sending it, K13 before accepting it.

package contract

import "slices"

// EvidenceType is one type of entry in the evidence chain.
type EvidenceType struct {
	Name    string   `json:"type"`
	Version int      `json:"version"`
	Writers []string `json:"writers"`
	// Exact says that Writers are names of units and that no other unit of the component may write the type,
	// because somebody acts upon its entries.
	Exact bool `json:"exact"`
	// Retention is the retention class of the personal parts.
	Retention string `json:"retention"`
	// Fields and Persons are schema names; Persons is empty when the type has no personal fields.
	Fields  string `json:"fields"`
	Persons string `json:"persons"`
	// Gone says that the release before this one did not write the version any more. Only a file with the
	// versions of earlier releases has such ones.
	Gone bool `json:"gone"`

	contract *Contract
}

// evidenceVersion is a version of a type.
type evidenceVersion struct {
	name    string
	version int
}

// EvidenceType returns the type with a name, e.g. f.access, in the version that this release writes.
func (c *Contract) EvidenceType(name string) (*EvidenceType, bool) {
	found, known := c.evidence[name]
	return found, known
}

// EvidenceVersion returns a version of a type: the one that this release writes, or the next one, which nobody
// writes yet and K13 takes already (K13 LLD 2.2). A file with the versions of earlier releases has those.
func (c *Contract) EvidenceVersion(name string, version int) (*EvidenceType, bool) {
	found, known := c.versions[evidenceVersion{name, version}]
	return found, known
}

// NewestVersion returns the highest version of a type that the contract has, or 0 when it has none.
func (c *Contract) NewestVersion(name string) int {
	newest := 0
	for known := range c.versions {
		if known.name == name {
			newest = max(newest, known.version)
		}
	}
	return newest
}

// AllowsWriter reports whether a workload may write entries of the type. The name of a component stands for
// all of its units, unless the type is exact.
func (t *EvidenceType) AllowsWriter(workload string) bool {
	if t.Exact {
		return slices.Contains(t.Writers, workload)
	}
	return includes(t.Writers, workload)
}

// CheckFields checks the fields of an entry, given as a JSON object.
func (t *EvidenceType) CheckFields(text []byte) error {
	return t.contract.checkJSON("fields", t.Fields, text)
}

// CheckPersonal checks the personal fields of one person in an entry, given as a JSON object.
func (t *EvidenceType) CheckPersonal(text []byte) error {
	if t.Persons == "" {
		return &Fault{"persons", []string{"are not part of " + t.Name}}
	}
	return t.contract.checkJSON("persons", t.Persons, text)
}

// schemaNames returns the schemas the type refers to.
func (t *EvidenceType) schemaNames() []string {
	if t.Persons == "" {
		return []string{t.Fields}
	}
	return []string{t.Fields, t.Persons}
}
