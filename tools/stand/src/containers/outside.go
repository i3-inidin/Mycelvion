// The outside world of the stand: the customer's identity provider with the program before it, those from
// whom the operator buys services, and the outer edge of K01 as long as there is no K01.

package containers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	providerImage = "quay.io/keycloak/keycloak:26.8.4" +
		"@sha256:d6fa62cdbf02f731d58ecc23d26dc90d3696a7bd839d6452189ad19b454bb165"
	// ownImage runs the program of the stand itself, which needs nothing around it.
	ownImage = "gcr.io/distroless/static-debian13:nonroot" +
		"@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5"

	// edgeName is the container that answers as the outer edge of K01, and edgeWorkload its name inside
	// the platform.
	edgeName     = "edge"
	edgeWorkload = "k01"
	// supplierName is the container that answers for everything the operator buys outside.
	supplierName = "supplier"
	// outsidePlace is where a program of the outside world finds its files.
	outsidePlace = "/run/outside"
	// providerWait bounds how long Keycloak may take until it answers.
	providerWait = 3 * time.Minute

	componentFile = "component.pem"
	bundleKeyFile = "bundle-key.pem"
)

// doors are the units to which the outer edge lets somebody through, and what each of them gets.
var doors = map[string][]string{"k02": outside.SigningIn, "k02-directory": outside.Bringing}

// addOutside adds the outside world to the installation. Its programs are no part of the platform: only
// the edge reaches it, as K01 does.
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
		openNetwork: {Address: s.openHost(supplierName), Aliases: []string{outside.StampHost}},
	}
	content.Services[supplierName] = supplier
	edge := s.own(program, edgeName, outside.EdgeFiles)
	edge.Networks[openNetwork] = attachment{Address: s.openHost(edgeName), Aliases: []string{outside.PlatformHost}}
	content.Services[edgeName] = edge
	return nil
}

// provider returns the container of Keycloak. It works in its own directories when it starts this way,
// so they cannot be closed.
func (s *Stand) provider() service {
	return service{
		Image: providerImage, User: "1000:0", Command: []string{"start-dev", "--import-realm"},
		Environment: map[string]string{
			"KC_HOSTNAME": "https://" + outside.ProviderHost, "KC_PROXY_HEADERS": "xforwarded",
		},
		Volumes:  []volume{s.input("outside/"+outside.RealmFiles, "/opt/keycloak/data/import")},
		Networks: map[string]attachment{outside.ProviderName: {}},
		Dropped:  []string{"ALL"}, Security: []string{"no-new-privileges:true"}, Memory: "1536m", Processes: 2048,
	}
}

// own returns a container that runs one of the programs of the outside world, whose command is its name.
func (s *Stand) own(program, name, files string) service {
	described := s.container(name, ownImage)
	described.Entry = []string{"/stand", "-directory", outsidePlace, name}
	described.Volumes = []volume{
		{Type: "bind", Source: program, Target: "/stand", ReadOnly: true},
		s.input("outside/"+files, outsidePlace),
	}
	return described
}

// invite gives the edge the certificate of K01.
func (s *Stand) invite(ctx context.Context) error {
	if _, err := s.Identity(ctx, edgeWorkload); err != nil {
		return err
	}
	files, err := os.OpenRoot(s.directory)
	if err != nil {
		return err
	}
	defer func() { _ = files.Close() }()
	for target, source := range map[string]string{
		componentFile: "acting/" + edgeWorkload + ".pem",
		bundleKeyFile: "enrolment/" + s.place(edgeWorkload) + "/bundle-key.pem",
	} {
		content, err := files.ReadFile(source)
		if err != nil {
			return err
		}
		if err := files.WriteFile("outside/"+outside.EdgeFiles+"/"+target, content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// Edge runs the outer edge of K01 in its container: it reaches K02 with the certificate of K01.
func Edge(ctx context.Context, directory string) error {
	name, nameErr := identity.NewName(Name, edgeWorkload)
	text, textErr := fs.ReadFile(os.DirFS(directory), bundleKeyFile)
	if err := errors.Join(nameErr, textErr); err != nil {
		return err
	}
	key, err := unit.ParseBundleKey(text)
	if err != nil {
		return err
	}
	own, err := identity.Enrol(ctx, identity.Enrolment{
		Name: name, Address: addressOf(Authority), BundleKey: key, State: filepath.Join(directory, componentFile),
	})
	if err != nil {
		return err
	}
	var ways []outside.Door
	for workload, requests := range doors {
		ways = append(ways, outside.Door{
			Requests: requests, Address: addressOf(workload), Transport: own.Transport(workload),
		})
	}
	return outside.Edge(ctx, directory, ways)
}

// Way returns the way of a browser on this machine to the outside world.
func (s *Stand) Way() (*http.Transport, error) {
	return outside.Way(s.path("outside"), map[string]string{
		outside.ProviderHost: s.openHost(outside.CustomerName), outside.PlatformHost: s.openHost(edgeName),
	})
}

// People returns the passwords of the customer's people by their names.
func (s *Stand) People() (map[string]string, error) {
	return outside.People(s.path("outside"))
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
