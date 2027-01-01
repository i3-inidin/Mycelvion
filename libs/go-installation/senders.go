// Who sends to a unit what belongs to no contract of ours, such as the adapter of K11 the requests for a tool
// to its guardian (K18 LLD 5.1).

package installation

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
)

// Senders are the units that send to another one what belongs to no contract of ours.
type Senders struct {
	// NamedIn is the member of the configuration that is the list of them.
	NamedIn string `json:"named_in"`
	// Port is the one at which the unit waits for them.
	Port int `json:"port"`
	// Workloads are those in the document of the unit. Without a document nobody knows them.
	Workloads []string `json:"-"`
}

// String implements fmt.Stringer: where the senders connect to, and who they are as far as it is known.
func (s *Senders) String() string {
	text := fmt.Sprintf("port %d from the units in %s of its configuration", s.Port, s.NamedIn)
	if len(s.Workloads) > 0 {
		text += ": " + strings.Join(s.Workloads, ", ")
	}
	return text
}

// sendersIn returns the workloads that may send to the unit according to a document that configures it.
func (u Unit) sendersIn(document []byte) ([]string, error) {
	var members map[string]jsontext.Value
	if err := json.Unmarshal(document, &members); err != nil {
		return nil, err
	}
	var workloads []string
	if err := json.Unmarshal(members[u.Senders.NamedIn], &workloads); err != nil {
		return nil, fmt.Errorf("the member %s is no list of units: %w", u.Senders.NamedIn, err)
	}
	return workloads, nil
}

// admit finds out from the document of a unit which others may send to it.
func (i *Installation) admit(unit *Unit, document []byte) error {
	workloads, err := unit.sendersIn(document)
	if err != nil {
		return err
	}
	for _, name := range workloads {
		if !slices.ContainsFunc(i.Units, func(each Unit) bool { return each.Workload == name }) {
			return fmt.Errorf("%s, which may send to %s, is no unit", name, unit.Name)
		}
	}
	unit.Senders.Workloads = workloads
	return nil
}
