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
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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
	// ModelsHost is where the provider answers from whom the operator buys models.
	ModelsHost = "models.example.org"

	// anchorFile has the certificate of the authority of the outside world, identityFile the key and the
	// certificate of a program, stampsFile those for time stamps, peopleFile the people with their
	// passwords, secretsFile what somebody proves themselves with, and modelsFile what the provider of models
	// wants to see.
	anchorFile   = "anchor.pem"
	identityFile = "identity.pem"
	stampsFile   = "stamps.pem"
	peopleFile   = "people.json"
	secretsFile  = "secrets.json"
	modelsFile   = "models.key"
	// AdministratorFile has the settings with which Keycloak makes its administrator at the first start.
	AdministratorFile = "administrator.env"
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

// What the configuration document of a unit has in the place of something that exists only while the stand
// runs.
const (
	// unknown stands for the authority of the outside world.
	unknown = "-----BEGIN CERTIFICATE-----\nof the outside world of the stand\n-----END CERTIFICATE-----\n"
	// unknownToken stands for the hash of the token with which the identity provider pushes, and unknownDay
	// for the last day of this token.
	unknownToken = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	unknownDay   = "2000-01-01"
)

// Create writes everything the outside world needs into a directory. The customer has a group with
// people in it for each of the names.
func Create(directory string, groups []string) error {
	authority, err := newAuthority()
	if err != nil {
		return err
	}
	people, own := peopleOf(groups), newSecrets()
	realm, realmErr := realmOf(groups, people)
	kept, keptErr := json.Marshal(own)
	list, listErr := json.Marshal(people)
	provider, providerErr := authority.certify(ProviderHost)
	supplier, supplierErr := authority.certify(StampHost, ToolHost, ModelsHost)
	stamps, stampsErr := authority.issue(timestamptest.Template())
	if err := errors.Join(realmErr, keptErr, listErr, providerErr, supplierErr, stampsErr); err != nil {
		return err
	}
	// Keycloak runs as a user of its own, so everybody on this machine can read its people. They exist
	// only here.
	if err := write(filepath.Join(directory, RealmFiles, realmName+"-realm.json"), realm, 0o755, 0o644); err != nil {
		return err
	}
	access := []byte("Bearer " + rand.Text())
	files := map[string][]byte{
		anchorFile: authority.anchor(), peopleFile: list, secretsFile: kept,
		AdministratorFile:                  own.environment(),
		CustomerFiles + "/" + anchorFile:   authority.anchor(),
		CustomerFiles + "/" + identityFile: provider,
		SupplierFiles + "/" + identityFile: supplier,
		SupplierFiles + "/" + stampsFile:   stamps,
		SupplierFiles + "/" + accessFile:   access,
		accessFile:                         access,
		SupplierFiles + "/" + modelsFile:   []byte(own.Models),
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

// Fill puts the authority of the outside world and the token of its identity provider into a configuration
// document that names them.
func Fill(directory string, document []byte) ([]byte, error) {
	anchor, err := fs.ReadFile(os.DirFS(directory), anchorFile)
	if err != nil {
		return nil, err
	}
	own, err := secretsOf(directory)
	if err != nil {
		return nil, err
	}
	for _, each := range [][2]string{
		{unknown, string(anchor)}, {unknownToken, string(wire.SHA256([]byte(own.Push)))},
		{unknownDay, time.Now().Add(pushLife).UTC().Format(time.DateOnly)},
	} {
		before, beforeErr := json.Marshal(each[0])
		after, afterErr := json.Marshal(each[1])
		if err := errors.Join(beforeErr, afterErr); err != nil {
			return nil, err
		}
		document = bytes.ReplaceAll(document, before, after)
	}
	return document, nil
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
