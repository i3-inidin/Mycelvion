// Knowledge spaces.

package knowledge

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Space is a named part of the knowledge of an area: the sources assigned to it and the statements about
// them (K09 LLD 2.3). The JSON names are those of k09.retrieval.v1.
type Space struct {
	ID   string    `json:"id"`
	Area wire.Area `json:"area"`
	Name string    `json:"name"`
	// DataClass is the highest class of a statement in the space.
	DataClass string `json:"data_class"`
	// Writers create and review statements, Readers see those that name no groups of their own.
	Writers  []string         `json:"writers"`
	Readers  []string         `json:"readers"`
	Evidence wire.EvidenceRef `json:"evidence"`
}
