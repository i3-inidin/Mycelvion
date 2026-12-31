// Package outside plays what lies around an installation: a customer with an identity provider and
// people, those from whom the operator buys services, and the hosts by which the platform is known there.
// Nothing of it belongs to the platform.
package outside

import (
	"bytes"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
)

const (
	// ProviderHost is where the customer's identity provider answers.
	ProviderHost = "idm.example.org"
	// PlatformHost is where the platform answers people and their programs.
	PlatformHost = "mycelvion.example.org"
	// FrontHost is where front agents answer people and agents from outside the organisation.
	FrontHost = "front.example.org"
	// Home is where K01 takes people back after they have signed in.
	Home = "https://" + PlatformHost + "/signed-in"
	// StampHost is where the time-stamping authority answers that the operator has chosen.
	StampHost = "tsa.example.org"

	// anchorFile has the certificate of the authority of the outside world, identityFile the key and the
	// certificate of a program, stampsFile those for time stamps, peopleFile the people with their
	// passwords.
	anchorFile   = "anchor.pem"
	identityFile = "identity.pem"
	stampsFile   = "stamps.pem"
	peopleFile   = "people.json"
)

// The directories of the outside world: one for each of its programs, one with a directory for each door
// of the platform, and what the identity provider reads when it starts.
const (
	CustomerFiles = "customer"
	DoorFiles     = "doors"
	SupplierFiles = "supplier"
	RealmFiles    = "realm"
)

// Doors are the hosts of the units that have an outer door, by who comes in there (contract k18.unit.v1).
var Doors = map[string]string{"people": PlatformHost, "customers": FrontHost}

// unknown stands in the configuration document of a unit for the authority of the outside world, which
// exists only while the stand runs.
const unknown = "-----BEGIN CERTIFICATE-----\nof the outside world of the stand\n-----END CERTIFICATE-----\n"

// Create writes everything the outside world needs into a directory. The customer has a group with
// people in it for each of the names.
func Create(directory string, groups []string) error {
	authority, err := newAuthority()
	if err != nil {
		return err
	}
	people := peopleOf(groups)
	realm, realmErr := realmOf(groups, people)
	list, listErr := json.Marshal(people)
	provider, providerErr := authority.certify(ProviderHost)
	supplier, supplierErr := authority.certify(StampHost, ToolHost)
	stamps, stampsErr := authority.issue(timestamptest.Template())
	if err := errors.Join(realmErr, listErr, providerErr, supplierErr, stampsErr); err != nil {
		return err
	}
	// Keycloak runs as a user of its own, so everybody on this machine can read its people. They exist
	// only here.
	if err := write(filepath.Join(directory, RealmFiles, realmName+"-realm.json"), realm, 0o755, 0o644); err != nil {
		return err
	}
	access := []byte("Bearer " + rand.Text())
	files := map[string][]byte{
		anchorFile: authority.anchor(), peopleFile: list,
		CustomerFiles + "/" + anchorFile:   authority.anchor(),
		CustomerFiles + "/" + identityFile: provider,
		SupplierFiles + "/" + identityFile: supplier,
		SupplierFiles + "/" + stampsFile:   stamps,
		SupplierFiles + "/" + accessFile:   access,
		accessFile:                         access,
	}
	for door, host := range Doors {
		shown, err := authority.certify(host)
		if err != nil {
			return err
		}
		files[DoorFiles+"/"+door+"/"+identityFile] = shown
	}
	for name, content := range files {
		if err := write(filepath.Join(directory, filepath.FromSlash(name)), content, 0o700, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// write writes a file and the directory it is in.
func write(name string, content []byte, directory, file os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), directory); err != nil {
		return err
	}
	return os.WriteFile(name, content, file)
}

// Fill puts the authority of the outside world into a configuration document that names it.
func Fill(directory string, document []byte) ([]byte, error) {
	anchor, err := fs.ReadFile(os.DirFS(directory), anchorFile)
	if err != nil {
		return nil, err
	}
	before, beforeErr := json.Marshal(unknown)
	after, afterErr := json.Marshal(string(anchor))
	return bytes.ReplaceAll(document, before, after), errors.Join(beforeErr, afterErr)
}

// People returns the passwords of the people of the customer by their names.
func People(directory string) (map[string]string, error) {
	text, err := fs.ReadFile(os.DirFS(directory), peopleFile)
	if err != nil {
		return nil, err
	}
	var people []person
	if err := json.Unmarshal(text, &people); err != nil {
		return nil, fmt.Errorf("people of the customer: %w", err)
	}
	passwords := map[string]string{}
	for _, each := range people {
		passwords[each.Name] = each.Password
	}
	return passwords, nil
}
