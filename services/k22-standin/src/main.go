// Command k22-standin is the development stand-in of K22: a certificate authority whose key lies in
// a file (ADR-0021, K22 LLD 7). It serves the same contract as Catenarch, so components do not
// notice the difference, and it refuses to start in any profile but development.
package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k22-standin/src/adapters/files"
	"github.com/i3-inidin/Mycelvion/services/k22-standin/src/api"
	"github.com/i3-inidin/Mycelvion/services/k22-standin/src/config"
	"github.com/i3-inidin/Mycelvion/services/k22-standin/src/domain/certificates"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component wires the parts of the stand-in.
func component() unit.Component {
	var registry *certificates.Registry
	return unit.Component{
		Workload: "k22",
		Version:  version,
		Enrol: func(ctx context.Context, name identity.Name, reader *settings.Reader) (*identity.Identity, error) {
			opened, err := open(name.Installation, reader)
			if err != nil {
				return nil, err
			}
			registry = opened
			return registry.Authority().Identity(ctx, name.Component)
		},
		Build: func(_ context.Context, base *unit.Base) (unit.Handler, error) {
			return api.New(base.Name.Installation, registry, base.Log), nil
		},
	}
}

// open loads the authority and gives every component a credential that has none it could use.
func open(installation string, reader *settings.Reader) (*certificates.Registry, error) {
	chosen, err := config.Read(reader)
	if err != nil {
		return nil, err
	}
	store, state, err := files.OpenState(chosen.StateDirectory)
	if err != nil {
		return nil, err
	}
	registry, err := certificates.Open(state, installation, chosen.Address, store)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKIXPublicKey(registry.Authority().BundleKey())
	if err != nil {
		return nil, fmt.Errorf("encode bundle key: %w", err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	for _, name := range chosen.Components {
		if err := files.WriteBundleKey(chosen.CredentialDirectory, name, key); err != nil {
			return nil, err
		}
		if err := handOut(registry, chosen.CredentialDirectory, name); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

// handOut gives a component a new credential unless it still has one it can use.
func handOut(registry *certificates.Registry, directory, name string) error {
	if !registry.NeedsCredential(name) {
		return nil
	}
	secret, err := registry.NewCredential(name)
	if err != nil {
		return err
	}
	return files.WriteCredential(directory, name, secret)
}
