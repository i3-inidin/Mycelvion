// Package trust connects a unit with the trust kernel: evidence (K13), halts (K14), keys (K18), tokens
// (K02), decisions and catalogues (K03). Every part is connected by its own method, so that the
// components of the kernel take only what exists before them (I-23).
package trust

import (
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
)

// beforeIdentity are the components that are ready without K02, because K02 or the way to halt the
// platform depends on them.
var beforeIdentity = []string{"k13", "k14", "k18", "k22"}

// Kernel makes the connections of one unit. Its methods read the addresses they need from the
// settings; a missing one ends the start together with every other fault of the settings.
type Kernel struct {
	base *unit.Base
	key  *jose.LocalSigner

	k02        *client.Client
	k02Address string
	source     *tokens.Source
}

// Connect prepares the connections of a unit; call it once in Build.
func Connect(base *unit.Base) (*Kernel, error) {
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		return nil, fmt.Errorf("key for access tokens: %w", err)
	}
	return &Kernel{base: base, key: key}, nil
}

// Client returns a client for any component. When a person or an agent is behind a call, it carries a
// token for that component.
func (k *Kernel) Client(provider client.Provider) *client.Client {
	if k.source == nil {
		calls := k.identity()
		k.source = tokens.NewSource(calls, k.k02Address, k.base.Catalogue, k.key)
	}
	return client.New(provider, k.base.Identity.Transport(provider.Workload), k.base.Catalogue, k.source)
}

// Evidence returns the writer for the evidence chain. It is also the recorder of refusals.
func (k *Kernel) Evidence() *evidence.Writer {
	workload := k.base.Name.Component
	connect := k.Client
	if evidence.NamesPeople(workload) {
		connect = k.plain
	}
	calls := connect(evidence.Provider(k.base.Settings.Address("K13_ADDRESS")))
	return evidence.NewWriter(workload, calls, k.base.Catalogue)
}

// Halts follows the halt state as long as the unit runs; without a current state the unit is not
// ready. Actions says that the component takes part in actions (K11, K19, K20).
func (k *Kernel) Halts(actions bool) *halt.Follower {
	provider := halt.Provider(k.base.Settings.Address("K14_ADDRESS"))
	follower := halt.NewFollower(k.plain(provider), k.base.Catalogue, actions, k.base.Log)
	k.base.Go("halt state", follower.Run)
	k.needs("halt state", provider, follower.Current)
	return follower
}

// needs registers a condition for readiness that a provider has to fulfil.
func (k *Kernel) needs(name string, provider client.Provider, current func() error) {
	k.base.Health.Add(name, func() error {
		if err := current(); err != nil {
			return k.base.Catalogue.New(provider.Failure,
				problem.WithProvider(provider.Workload), problem.WithCause(err))
		}
		return nil
	})
}

// Keys returns the access to the component's keys. K18 needs the token of a person only for that
// person's own rings.
func (k *Kernel) Keys(personal bool) *keys.Service {
	connect := k.plain
	if personal {
		connect = k.Client
	}
	return keys.NewService(connect(keys.Provider(k.base.Settings.Address("K18_ADDRESS"))), k.base.Catalogue)
}

// Verifier checks the access tokens of callers. It follows the list of revocations as long as the
// unit runs.
func (k *Kernel) Verifier() *callctx.Verifier {
	calls := k.identity()
	revocations := tokens.NewRevocations(calls, k.base.Log)
	k.base.Go("revocations", revocations.Run)
	number, _, _ := strings.Cut(k.base.Name.Component, "-")
	if !slices.Contains(beforeIdentity, number) {
		k.needs("revocations", tokens.Provider(k.k02Address), revocations.Current)
	}
	return &callctx.Verifier{
		Issuer: k.base.Settings.Address("ISSUER"), Audience: number,
		Keys: tokens.Keys(calls).KeySet, Cutoffs: revocations,
	}
}

// Decisions returns the client of K03.
func (k *Kernel) Decisions() *decision.Client {
	calls := k.Client(decision.Provider(k.base.Settings.Address("K03_ADDRESS")))
	return decision.NewClient(calls, k.base.Catalogue)
}

// Catalogues follows the catalogues of K03 as long as the unit runs; without any the unit is not
// ready.
func (k *Kernel) Catalogues() *catalogue.Follower {
	provider := decision.Provider(k.base.Settings.Address("K03_ADDRESS"))
	follower := catalogue.NewFollower(k.plain(provider), k.base.Catalogue, k.base.Log)
	k.base.Go("catalogues", follower.Run)
	k.needs("catalogues", provider, follower.Current)
	return follower
}

// Written returns the way to the entries that the component has written itself.
func (k *Kernel) Written() *evidence.Reader {
	return evidence.NewReader(k.plain(evidence.Provider(k.base.Settings.Address("K13_ADDRESS"))))
}

// Guarded returns the settings of a server above the trust kernel: K02 vouches for callers, K14
// decides whether a call may start, and the reason of every refusal goes to K13. The gate is what
// Halts returns, or nil for a component whose design names no halts.
func (k *Kernel) Guarded(gate server.Gate, provided ...server.Provided) server.Settings {
	return server.Settings{Provided: provided, Verifier: k.Verifier(), Gate: gate, Recorder: k.Evidence()}
}

// identity returns the client of K02, which needs no token.
func (k *Kernel) identity() *client.Client {
	if k.k02 == nil {
		k.k02Address = k.base.Settings.Address("K02_ADDRESS")
		k.k02 = k.plain(tokens.Provider(k.k02Address))
	}
	return k.k02
}

// plain returns a client for calls without a person's token.
func (k *Kernel) plain(provider client.Provider) *client.Client {
	return client.New(provider, k.base.Identity.Transport(provider.Workload), k.base.Catalogue, nil)
}
