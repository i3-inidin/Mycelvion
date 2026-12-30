// Components that may act without a person (contract k02.configuration.v1, services).

package tokens

import (
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Service is a component that may act on its own account, for background work.
type Service struct {
	// Name is the one in its certificate.
	Name string
	// Areas has at least one; the first counts when the component names none.
	Areas []wire.Area
	// Scope is what its tokens are for at most.
	Scope Scope
}

// Services are the listed components by their pseudonym.
type Services map[wire.Pseudonym]Service

// NewServices returns the services of an installation. Each component is listed once.
func NewServices(listed ...Service) (Services, error) {
	services := make(Services, len(listed))
	for _, service := range listed {
		pseudonym := pseudonymOf(service.Name)
		if _, twice := services[pseudonym]; twice || len(service.Areas) == 0 || len(service.Scope) == 0 {
			return nil, fmt.Errorf("service %q is listed twice, or has no area or no scope", service.Name)
		}
		services[pseudonym] = service
	}
	return services, nil
}

// pseudonymOf returns the name of a component where people have a pseudonym.
func pseudonymOf(name string) wire.Pseudonym {
	return wire.Pseudonym("s-" + name)
}
