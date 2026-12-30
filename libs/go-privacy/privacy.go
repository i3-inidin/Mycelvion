// Package privacy is the side of a component that keeps data of people towards K17 (K17 LLD 3.2). It
// takes the requests of people from the events of K17 and keeps them in the component's own database,
// asks for legal holds before an erasure, has the component do its part, and confirms the result until
// K17 has it. A component brings only what is special about it: its duties.
package privacy

import (
	"embed"
	"io/fs"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
)

const (
	// Subject carries the requests of people.
	Subject = "mycelvion.k17.requests"
	// Purpose is the one of every call between K17 and a component that keeps data of people.
	Purpose = "system.data-requests"
)

var (
	//go:embed generated/k17.privacy.v1.json
	privacyText []byte
	//go:embed generated/k17.events.v1.json
	eventsText []byte
	//go:embed migrations/*.sql
	migrations embed.FS
)

var (
	// Contract is the interface of K17, k17.privacy.v1.
	Contract = contract.MustLoad(privacyText)
	// Events are what K17 publishes, k17.events.v1. A component names them with Subject among those it
	// follows, so that the event transport lets it.
	Events = contract.MustLoad(eventsText)
)

// Provider describes K17 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k17", Address: address, Contract: Contract}
}

// Tables are those of this library in the database of the component, for store.Open.
func Tables() store.Part {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err) // The directory is part of the program.
	}
	return store.Part{Name: "privacy", Files: files}
}
