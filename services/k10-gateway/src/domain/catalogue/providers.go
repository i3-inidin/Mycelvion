// Changes of providers (K10 LLD 5.1).

package catalogue

import "context"

// AddProvider adds a provider.
func (a *Administration) AddProvider(ctx context.Context, records Records, entry Provider) (*Provider, error) {
	if err := a.own(ctx, records, entry); err != nil {
		return nil, err
	}
	entry.Revision = 1
	return a.keepProvider(ctx, records, entry, kindAdded)
}

// ChangeProvider replaces a provider as long as it still has the revision that the person has seen.
func (a *Administration) ChangeProvider(
	ctx context.Context, records Records, entry Provider, on Base,
) (*Provider, error) {
	before, err := records.Provider(ctx, entry.ID)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, a.problems.New("invalid.not_found")
	}
	if before.Revision != on.Revision {
		return nil, a.problems.New("conflict.revision")
	}
	if err := a.remains(before.fixed(), entry.fixed()); err != nil {
		return nil, err
	}
	if !before.onlyWithdrawnBy(entry) {
		if err := a.Freshly(on.SignedIn); err != nil {
			return nil, err
		}
	}
	if entry.CredentialRef != before.CredentialRef {
		if err := a.own(ctx, records, entry); err != nil {
			return nil, err
		}
	}
	entry.Revision = on.Revision + 1
	return a.keepProvider(ctx, records, entry, kindOf(before.State, entry.State))
}

// own refuses a credential that another provider has: the key of one host would go to another (K10 LLD 5.1).
func (a *Administration) own(ctx context.Context, records Records, entry Provider) error {
	if entry.CredentialRef == "" {
		return nil
	}
	holder, err := records.Holder(ctx, entry.CredentialRef)
	if err != nil {
		return err
	}
	if holder != "" && holder != entry.ID {
		return a.unfit("credential_ref belongs to another provider")
	}
	return nil
}

// keepProvider checks, stores and proves a provider. To withdraw one works whatever is wrong with its entry.
func (a *Administration) keepProvider(
	ctx context.Context, records Records, entry Provider, kind string,
) (*Provider, error) {
	if entry.State == "" {
		entry.State = Available
	}
	if fault := entry.fault(); fault != "" && kind != kindWithdrawn {
		return nil, a.unfit(fault)
	}
	if err := records.KeepProvider(ctx, entry); err != nil {
		return nil, err
	}
	return &entry, records.Prove(ctx, Change{
		Object: objectProvider, ID: entry.ID, Kind: kind, Revision: entry.Revision, Entry: entry,
		Events: []Event{{"k10.provider.changed", map[string]any{"provider": entry.ID, "state": entry.State}, true}},
	})
}
