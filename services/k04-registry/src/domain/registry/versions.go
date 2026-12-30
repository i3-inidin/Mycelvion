// Registering and reading versions (K04 LLD 2.1, 2.2 and 3).

package registry

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/manifest"
)

// AddVersion registers a version of an entry. Nothing of it can run until it is admitted, or takes over
// the admissions of the version before it.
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
	if _, err := r.checkManifest(entry, version); err != nil {
		return Version{}, err
	}
	heirs, err := r.heirs(ctx, book, entry, version)
	if err != nil {
		return Version{}, err
	}
	if err := book.AddVersion(ctx, entry, version); err != nil {
		return Version{}, err
	}
	version.InheritedIn, err = r.inherit(ctx, book, heirs)
	return version, err
}

// checkManifest returns what the manifest of a version declares. It refuses one that does not fit its
// kind, its entry or this installation. Entry and installation can change after a version was
// registered, so this counts again when somebody asks for an admission.
func (r *Registry) checkManifest(entry Entry, version Version) (manifest.Manifest, error) {
	declared, err := manifest.Read(string(entry.Kind), string(version.Origin), version.Manifest)
	var fault *manifest.Fault
	switch {
	case errors.As(err, &fault) && fault.AboutPeople:
		return declared, refuse(InvalidPurpose, fault.Detail)
	case errors.As(err, &fault):
		return declared, refuse(InvalidManifest, fault.Detail)
	case err != nil:
		return declared, err
	}
	if err := checkEntry(entry, version, declared); err != nil {
		return declared, err
	}
	return declared, r.checkDataClasses(declared)
}

// checkEntry refuses a manifest that says something else than its entry and its version.
func checkEntry(entry Entry, version Version, declared manifest.Manifest) error {
	switch {
	case declared.Name != "" && declared.Name != entry.Subject:
		return refuse(InvalidManifest, "its name is not the subject of the entry")
	case declared.Version != "" && declared.Version != version.Number.String():
		return refuse(InvalidManifest, "its version is not the one that is registered")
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
func (r *Registry) checkDataClasses(declared manifest.Manifest) error {
	for _, class := range declared.DataClasses {
		known, err := r.access.DataClass(class)
		if err != nil {
			return err
		}
		if !known {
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
