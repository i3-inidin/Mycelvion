// Command k18-companion stands before a program that is not ours, such as a search engine, and gives it
// a place in the installation: the certificate of its name, the units that may use it and those that it
// may call, and limits (K18 LLD 5.1). One companion serves one program.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/companion"
	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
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

// build connects the program with the units that use it and with those that it calls.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	chosen := config.Read(base.Settings)
	chain := client.New(evidence.Provider(base.Settings.Address("K13_ADDRESS")),
		base.Identity.Transport("k13"), base.Catalogue, nil)
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	front, err := companion.New(companion.Settings{
		Workload: base.Name.Component, Target: chosen.Program, Paths: chosen.Paths, Callers: chosen.Callers,
		Reaches: chosen.Reaches, Connect: base.Identity.Transport, Catalogue: base.Catalogue, Log: base.Log,
		Recorder: evidence.NewWriter(base.Name.Component, chain, base.Catalogue),
		InFlight: chosen.InFlight, BodyLimit: chosen.BodyLimit, Time: chosen.Time,
	})
	if err != nil {
		return nil, err
	}
	base.Health.Add("program", front.Probe(chosen.HealthPath))
	if front.Outbound() == nil {
		return front, nil
	}
	return front, listenToProgram(ctx, base, chosen.Outbound, front.Outbound())
}

// errOpenToAll is the reason not to start: whoever reaches the listener gets the certificate of the
// program for its calls.
var errOpenToAll = errors.New("PROGRAM_OUTBOUND_LISTEN is not an address that only the program reaches")

// listenToProgram takes the calls of the program beside the server of the unit. The name of the address
// leads only into the network that the companion shares with the program.
func listenToProgram(ctx context.Context, base *unit.Base, address string, out *companion.Outbound) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("open the listener for the program: %w", err)
	}
	if own, isTCP := listener.Addr().(*net.TCPAddr); !isTCP || own.IP.IsUnspecified() {
		return errors.Join(errOpenToAll, listener.Close())
	}
	base.Log.Info("the program can call others", "address", listener.Addr().String())
	base.Go("outbound", func(ctx context.Context) error {
		return server.ListenPlain(ctx, listener, out, base.Log)
	})
	return nil
}
