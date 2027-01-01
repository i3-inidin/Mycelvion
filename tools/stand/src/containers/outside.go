// The outside world of the stand: the customer's identity provider with the program before it, those from
// whom the operator buys services, and the places at which it finds the outer doors of the platform.

package containers

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	providerImage = "quay.io/keycloak/keycloak:26.8.4" +
		"@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165"
	// ownImage runs the program of the stand itself, which needs nothing around it.
	ownImage = "gcr.io/distroless/static-debian13:nonroot" +
		"@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5"

	// supplierName is the container that answers for everything the operator buys outside.
	supplierName = "supplier"
	// outsidePlace is where a program of the outside world finds its files, doorPlace where a unit finds
	// the certificate of its outer door.
	outsidePlace = "/run/outside"
	doorPlace    = "/run/door"
	// providerWait bounds how long Keycloak may take until it answers.
	providerWait = 3 * time.Minute
)

// addOutside adds the outside world to the installation. Its programs are no part of the platform and
// do not reach it, except through the outer doors.
func (s *Stand) addOutside(content *file) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	content.Networks[openNetwork] = network{IPAM: within(openSubnet)}
	content.Networks[outside.ProviderName] = network{Internal: true}
	content.Services[outside.ProviderName] = s.provider()
	customer := s.own(program, outside.CustomerName, outside.CustomerFiles)
	customer.Networks = map[string]attachment{
		openNetwork:          {Address: s.openHost(outside.CustomerName), Aliases: []string{outside.ProviderHost}},
		outside.ProviderName: {},
	}
	content.Services[outside.CustomerName] = customer
	supplier := s.own(program, supplierName, outside.SupplierFiles)
	supplier.Networks = map[string]attachment{
		openNetwork: {
			Address: s.openHost(supplierName),
			Aliases: []string{outside.StampHost, outside.ToolHost, outside.ModelsHost},
		},
	}
	content.Services[supplierName] = supplier
	return nil
}

// open returns the place of a unit in the outside world. One with an outer door is known there by a host.
func (s *Stand) open(unit installation.Unit, place string) attachment {
	found := attachment{Address: s.openHost(place)}
	if unit.Door != "" {
		found.Aliases = []string{outside.Doors[unit.Door]}
	}
	return found
}

// provider returns the container of Keycloak. It works in its own directories when it starts this way,
// so they cannot be closed.
func (s *Stand) provider() service {
	return service{
		Image: providerImage, User: "1000:0", Command: []string{"start-dev", "--import-realm"},
		Environment: map[string]string{
			"KC_HOSTNAME": "https://" + outside.ProviderHost, "KC_PROXY_HEADERS": "xforwarded",
		},
		Settings: []string{s.path("outside", outside.AdministratorFile)},
		Volumes:  []volume{s.input("outside/"+outside.RealmFiles, "/opt/keycloak/data/import")},
		Networks: map[string]attachment{outside.ProviderName: {}},
		Dropped:  []string{"ALL"}, Security: []string{"no-new-privileges:true"}, Memory: "1536m", Processes: 2048,
	}
}

// own returns a container that runs a program of the outside world, whose command is its name.
func (s *Stand) own(program, name, files string) service {
	described := s.container(name, ownImage)
	described.Entry = []string{"/stand", "-directory", outsidePlace, name}
	described.Volumes = []volume{
		{Type: "bind", Source: program, Target: "/stand", ReadOnly: true},
		s.input("outside/"+files, outsidePlace),
	}
	return described
}

// Way returns the way of a browser on this machine to the outside world.
func (s *Stand) Way() (*http.Transport, error) {
	places := map[string]string{
		outside.ProviderHost: s.openHost(outside.CustomerName), outside.ToolHost: s.openHost(supplierName),
	}
	for _, unit := range s.installation.Units {
		if unit.Door != "" {
			places[outside.Doors[unit.Door]] = s.openHost(unit.Places()[0])
		}
	}
	return outside.Way(s.path("outside"), places)
}

// Administrator returns the customer's administrator, who changes the accounts of people.
func (s *Stand) Administrator() (*outside.Administrator, error) {
	way, err := s.Way()
	if err != nil {
		return nil, err
	}
	return outside.NewAdministrator(s.path("outside"), way)
}

// People returns the passwords of the customer's people by their names.
func (s *Stand) People() (map[string]string, error) {
	return outside.People(s.path("outside"))
}

// ModelsCredential returns what the operator got from the provider of models.
func (s *Stand) ModelsCredential() (string, error) {
	return outside.ModelsCredential(s.path("outside"))
}

// ToolAccess returns what the operator got for the ERP system: the value of the header Authorization.
func (s *Stand) ToolAccess() (string, error) {
	return outside.Access(s.path("outside"))
}

// SharedFiles returns the names of the files that the ERP system has.
func (s *Stand) SharedFiles(ctx context.Context) ([]string, error) {
	way, err := s.Way()
	if err != nil {
		return nil, err
	}
	defer way.CloseIdleConnections()
	return outside.Files(ctx, way, s.path("outside"))
}

// awaitOutside waits until the identity provider answers.
func (s *Stand) awaitOutside(ctx context.Context) error {
	way, err := s.Way()
	if err != nil {
		return err
	}
	defer way.CloseIdleConnections()
	return retry(ctx, providerWait, func() error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, outside.Metadata, nil)
		if err != nil {
			return err
		}
		response, err := way.RoundTrip(request)
		if err != nil {
			return fmt.Errorf("the customer's identity provider does not answer: %w", err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("the customer's identity provider answers with status %d", response.StatusCode)
		}
		return nil
	})
}
