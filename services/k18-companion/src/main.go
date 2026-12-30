// Command k18-companion stands before a program that is not ours, such as a search engine, and gives it
// a place in the installation: the certificate of its name, the units that may use it, and limits
// (K18 LLD 5.1). One companion serves one program.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/companion"
	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k18-companion/src/config"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(run(os.Args[1:]))
}

// run finds out which program the companion serves and then runs as a unit with the name of the
// program, whose component also gives all other settings their prefix.
func run(arguments []string) int {
	reader := settings.New("k18", os.LookupEnv)
	program := reader.Text("PROGRAM")
	if err := reader.Err(); err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("ended with an error", "error", err)
		return 1
	}
	return unit.Main(component(program), arguments)
}

// component describes the companion of a program, given by the name in its certificate.
func component(program string) unit.Component {
	described := unit.Component{Workload: program, Version: version, Build: build}
	described.Catalogue = problem.Shared(described.Number())
	return described
}

// build connects the program with the units that use it.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	chosen := config.Read(base.Settings)
	chain := client.New(evidence.Provider(base.Settings.Address("K13_ADDRESS")),
		base.Identity.Transport("k13"), base.Catalogue, nil)
	front, err := companion.New(companion.Settings{
		Target: chosen.Program, Callers: chosen.Callers, Catalogue: base.Catalogue, Log: base.Log,
		Recorder: evidence.NewWriter(base.Name.Component, chain, base.Catalogue),
		InFlight: chosen.InFlight, BodyLimit: chosen.BodyLimit, Time: chosen.Time,
	})
	if err != nil {
		return nil, err
	}
	base.Health.Add("program", front.Probe(chosen.HealthPath))
	return front, nil
}
