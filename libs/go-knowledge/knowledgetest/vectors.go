// The index of the vectors: Qdrant as services/k09-vectors describes it.

package knowledgetest

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	// Vectors is the name of the index of the vectors.
	Vectors = "k09-vectors"

	qdrant = "qdrant/qdrant:v1.21.0-unprivileged" +
		"@sha256:fb311b3c104360680119824dd722ba596c89a9bea94abb05bbad6f00aaa261da"
	// comparing is the configuration of the index.
	comparing = `log_level: INFO
telemetry_disabled: true
storage:
  snapshots_path: /tmp/snapshots
service:
  grpc_port: null
  enable_cors: false
  enable_static_content: false
  enable_snapshot_url_recovery: false
`
)

// StartVectors runs the index behind its companion and returns the setting with which a unit of K09
// reaches it.
func StartVectors(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	program := launch(t, Vectors, "/readyz", containertest.Program{
		Image: qdrant, Port: 6333, Files: map[string][]byte{"qdrant.yaml": []byte(comparing)},
		Options: confined("1000:1000",
			"--volume", "/qdrant/storage", "--env", "QDRANT_INIT_FILE_PATH=/tmp/initialized",
		),
		Arguments: []string{"./qdrant", "--config-path", "/input/qdrant.yaml"},
	})
	return map[string]string{
		"K09_VECTORS_ADDRESS": installation.Program(Vectors, program.Address, "k09-ingest", "k09"),
	}
}
