// Command k09-connector-files: keeps K09 in step with the files in a directory (ADR-0044).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/worker"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k09-connector-files/src/adapters/directory"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(worker.Main(files(), os.Args[1:]))
}

// files describes the connector.
func files() worker.Connector {
	return worker.Connector{Standard: "files", Workload: "k09-connector-files", Version: version, Open: open}
}

// open returns the adapter for the directory that the installation gives the unit. It need not be there yet:
// until it is, the source counts as away.
func open(_ context.Context, base *unit.Base) (connector.Adapter, error) {
	return directory.New(base.Settings.Text("FILES_DIR")), nil
}
