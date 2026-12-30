// Registering and reading versions (K04 LLD 2.1, 2.2 and 3).

package registry

import (
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/manifest"
)

// AddVersion registers a version of an entry. Nothing of it can run until it is admitted.
func (r *Registry) AddVersion(
	ctx context.Context, book Book, by Person, id wire.ID, wanted NewVersion,
) (Version, error) {
	entry, err := r.managed(ctx, book, by, id)
	if err != nil {
		return Version{}, err
	}
	if entry.State == Retired {
		return Version{}, refuse(WrongState, "the entry is retired")
	}
	if err := r.enabled(entry.Kind); err != nil {
		return Version{}, err
	}
	version, err := wanted.version(entry, by)
	if err != nil {
		return Version{}, err
	}
	if err := r.checkManifest(ctx, entry, version); err != nil {
		return Version{}, err
	}
	return version, book.AddVersion(ctx, entry, version)
}

// checkManifest refuses a manifest that does not fit its kind, its entry or this installation.
func (r *Registry) checkManifest(ctx context.Context, entry Entry, version Version) error {
	declared, err := manifest.Read(string(entry.Kind), string(version.Origin), version.Manifest)
	var fault *manifest.Fault
	switch {
	case errors.As(err, &fault) && fault.AboutPeople:
		return refuse(InvalidPurpose, fault.Detail)
	case errors.As(err, &fault):
		return refuse(InvalidManifest, fault.Detail)
	case err != nil:
		return err
	case declared.Name != "" && declared.Name != entry.Subject:
		return refuse(InvalidManifest, "its name is not the subject of the entry")
	case declared.Version != "" && declared.Version != version.Number.String():
		return refuse(InvalidManifest, "its version is not the one that is registered")
	}
	if err := checkEntry(entry, declared); err != nil {
		return err
	}
	return r.checkDataClasses(ctx, declared)
}

// checkEntry refuses a manifest that says something else than its entry. The entry can change later, so
// this counts again when somebody asks for an admission.
func checkEntry(entry Entry, declared manifest.Manifest) error {
	switch {
	case declared.Purpose != "" && declared.Purpose != entry.Purpose:
		return refuse(InvalidManifest, "its purpose is not that of the entry")
	case declared.PeopleRelated && entry.Risk != High:
		return refuse(InvalidManifest, "people_related: such an agent has the risk class high")
	case declared.Organisational && entry.Risk == Minimal:
		return refuse(InvalidManifest, "organisational: such an agent has at least the risk class limited")
	}
	return nil
}

// checkDataClasses refuses data classes that the installation does not have.
func (r *Registry) checkDataClasses(ctx context.Context, declared manifest.Manifest) error {
	if len(declared.DataClasses) == 0 {
		return nil
	}
	known, err := r.access.DataClasses(ctx)
	if err != nil {
		return err
	}
	for _, class := range declared.DataClasses {
		if !slices.Contains(known, class) {
			return refuse(InvalidManifest, "data classes: "+class+" is not in the catalogue")
		}
	}
	return nil
}

// Versions returns a page of the versions of an entry, newest first, to a person who may read it. The
// page begins after a number.
func (r *Registry) Versions(
	ctx context.Context, by Person, id wire.ID, after Number, limit int,
) ([]Version, error) {
	if _, err := r.Entry(ctx, &by, id); err != nil {
		return nil, err
	}
	return r.records.Versions(ctx, id, after, limit)
}

// Version returns one version to a person who may read its entry, or to a component on its own account,
// for which by is nil.
func (r *Registry) Version(ctx context.Context, by *Person, id wire.ID, number Number) (Version, error) {
	if _, err := r.Entry(ctx, by, id); err != nil {
		return Version{}, err
	}
	found, err := r.records.Version(ctx, id, number)
	if err != nil {
		return Version{}, err
	}
	if found == nil {
		return Version{}, unknown()
	}
	return *found, nil
}
