// Package directory asks who answers for an agent or a tool (K21 LLD 2, step 4): K02 knows it for agents,
// K04 for tools and for every entry of the registry. K02 also knows which entry an agent has.
package directory

import (
	"context"
	_ "embed"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	// timeout bounds one question. An incident does not wait longer for those who answer for it.
	timeout = 2 * time.Second
	// registryPurpose is that of reading entries at K04 (contract k03.catalogues.v1).
	registryPurpose = "system.admissions"
	// allEntries is more than the entries of one tool: it has one for each area.
	allEntries = "200"
)

//go:embed generated/k04.registry.v1.json
var registryText []byte

// Registry is the interface of K04.
var Registry = contract.MustLoad(registryText)

// Directory knows who answers for agents and tools. It implements desk.Directory.
type Directory struct {
	agents  *client.Client
	entries *client.Client
}

// New returns the directory of an installation. One unit of K02 answers everything unless the installation
// runs its directory apart.
func New(kernel *trust.Kernel, settings *config.Reader) *Directory {
	name := "K02_ADDRESS"
	if settings.Optional("FACTS_ADDRESS", "") != "" {
		name = "FACTS_ADDRESS"
	}
	identity := tokens.Provider(settings.Address(name))
	identity.Timeout = timeout
	return &Directory{
		agents: kernel.Client(identity),
		entries: kernel.Client(client.Provider{
			Workload: "k04", Address: settings.Address("K04_ADDRESS"), Contract: Registry, Timeout: timeout,
		}),
	}
}

// answering is what K02 says of an agent, and K04 of an entry, about those who answer for it.
type answering struct {
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Area        wire.Area      `json:"area"`
	State       string         `json:"state"`
	// Entry is only in what K02 says of an agent.
	Entry string `json:"admission_ref"`
}

// WhoAnswers implements desk.Directory. K21 asks on its own account, also after the report of a person:
// what that person may see of an agent or a tool does not matter here.
func (d *Directory) WhoAnswers(
	ctx context.Context, part signals.Part, name string,
) (incidents.Answerable, error) {
	call, _ := callctx.From(ctx)
	call.Token = nil
	switch part {
	case signals.Agent:
		call.Purpose = incidents.Purpose
		found, err := d.agent(ctx, call, name)
		if err != nil || found == nil {
			return incidents.Answerable{}, err
		}
		return summary([]answering{*found}), nil
	case signals.Tool:
		call.Purpose = registryPurpose
		return d.tool(ctx, call, name)
	default:
		return incidents.Answerable{}, nil
	}
}

// Entry implements desk.Directory. A reference that is no ID of an entry leads nowhere either.
func (d *Directory) Entry(ctx context.Context, agent wire.Pseudonym) (wire.ID, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, incidents.Purpose
	found, err := d.agent(ctx, call, string(agent))
	if err != nil || found == nil {
		return "", err
	}
	entry, err := wire.ParseID(found.Entry)
	if err != nil {
		return "", nil
	}
	return entry, nil
}

// Keepers implements desk.Directory.
func (d *Directory) Keepers(ctx context.Context, entry wire.ID) (incidents.Answerable, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, registryPurpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var found answering
	input := client.Input{Path: map[string]string{"entry": string(entry)}}
	if _, err := d.entries.Call(ctx, "getEntry", input, &found); err != nil {
		return incidents.Answerable{}, err
	}
	return summary([]answering{found}), nil
}

// agent asks K02 about an agent. It returns nil for one that K02 does not know.
func (d *Directory) agent(ctx context.Context, call callctx.Call, name string) (*answering, error) {
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var found answering
	_, err := d.agents.Call(ctx, "getAgent", client.Input{Path: map[string]string{"agent": name}}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil, nil
	}
	return &found, err
}

// tool asks K04 about a tool. Several areas can have it, each with an entry of its own.
func (d *Directory) tool(
	ctx context.Context, call callctx.Call, name string,
) (incidents.Answerable, error) {
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var found []answering
	query := url.Values{"kind": {"tool"}, "subject": {name}, "limit": {allEntries}}
	if _, err := d.entries.Call(ctx, "listEntries", client.Input{Query: query}, &found); err != nil {
		return incidents.Answerable{}, err
	}
	return summary(slices.DeleteFunc(found, func(each answering) bool { return each.State != "active" })), nil
}

// summary returns everybody who answers for one of the entries, each once, and their area if it is the
// same for all.
func summary(found []answering) incidents.Answerable {
	var made incidents.Answerable
	for index, each := range found {
		if index == 0 {
			made.Area = each.Area
		} else if made.Area != each.Area {
			made.Area = ""
		}
		for _, person := range []wire.Pseudonym{each.Owner, each.Responsible} {
			if len(made.People) < incidents.MostOwners && !slices.Contains(made.People, person) {
				made.People = append(made.People, person)
			}
		}
	}
	return made
}
