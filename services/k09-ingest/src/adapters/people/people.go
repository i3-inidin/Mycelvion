// Package people asks K02 who the people are that a source names in its rights (K09 LLD 3.2).
package people

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// lot is the number of people K02 looks up at once.
const lot = 500

// Directory finds the pseudonyms of people.
type Directory struct {
	calls    *client.Client
	problems *problem.Catalogue
}

// New returns a directory that asks K02. The catalogue is the unit's own.
func New(calls *client.Client, catalogue *problem.Catalogue) *Directory {
	return &Directory{calls, catalogue}
}

// Resolve returns the pseudonyms by the subjects at an IDM, each of which is given once. Those K02 does
// not know are missing.
func (d *Directory) Resolve(
	ctx context.Context, idm string, subjects []string,
) (map[string]wire.Pseudonym, error) {
	found := make(map[string]wire.Pseudonym, len(subjects))
	for some := range slices.Chunk(subjects, lot) {
		var answer struct {
			People []struct {
				Subject string         `json:"subject"`
				Person  wire.Pseudonym `json:"person"`
			} `json:"people"`
		}
		wanted := map[string]any{"idm": idm, "subjects": some}
		_, err := d.calls.Call(ctx, "resolvePeople", client.Input{Body: wanted}, &answer)
		if refused, answered := client.Received(err); answered && refused.HasReason("invalid.not_found") {
			return nil, d.problems.New("invalid.source",
				problem.WithDetail("idm: K02 does not know the connection "+idm), problem.WithCause(err))
		}
		if err != nil {
			return nil, err
		}
		for _, each := range answer.People {
			found[each.Subject] = each.Person
		}
	}
	return found, nil
}
