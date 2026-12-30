package api_test

import (
	"context"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/api"
)

// A component gets no answer from a unit that does not know what K02 has cut off.
func TestAComponentWaitsForTheStateOfThePlatform(t *testing.T) {
	missing := errors.New("no list yet")
	handlers := api.New(nil, nil, func(context.Context) error { return missing }).Handlers()
	for _, operation := range []string{"listEntries", "getEntry", "checkAdmission"} {
		if _, err := handlers[operation](t.Context(), &server.Request{}); !errors.Is(err, missing) {
			t.Errorf("%s: %v", operation, err)
		}
	}
}
