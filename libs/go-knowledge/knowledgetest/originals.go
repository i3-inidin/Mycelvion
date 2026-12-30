// The store for originals: Garage as services/k09-originals describes it, with one node and one bucket.

package knowledgetest

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	// Originals is the name of the store.
	Originals = "k09-originals"

	garage = "dxflrs/garage:v2.6.0@sha256:4b5a318fc9fe2fbec5d3af590eeafe05d83492e6411266fa0b9e215c20264013"
	// layout is the configuration of the store. What its nodes would share is no secret with one node.
	layout = `metadata_dir = "/data/metadata"
data_dir = "/data/content"
db_engine = "sqlite"
replication_factor = 1
rpc_bind_addr = "127.0.0.1:3901"
rpc_public_addr = "127.0.0.1:3901"
rpc_secret = "0000000000000000000000000000000000000000000000000000000000000000"
[s3_api]
s3_region = "garage"
api_bind_addr = "0.0.0.0:3900"
`
)

// StartOriginals runs the store behind its companion and returns the settings with which a unit of K09
// reaches it.
func StartOriginals(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	program := launch(t, Originals, "/", containertest.Program{
		Image: garage, Port: 3900, Files: map[string][]byte{"garage.toml": []byte(layout)},
		Options: []string{
			"--volume", "/data", "--env", "GARAGE_CONFIG_FILE=/input/garage.toml",
			"--env", "GARAGE_DEFAULT_BUCKET=originals",
			"--env", "GARAGE_DEFAULT_ACCESS_KEY=GK" + strings.Repeat("0", 32),
			"--env", "GARAGE_DEFAULT_SECRET_KEY=" + strings.Repeat("0", 64),
		},
		Arguments: []string{"/garage", "server", "--single-node", "--default-bucket"},
	})
	return map[string]string{
		"K09_ORIGINALS_ADDRESS": installation.Program(Originals, program.Address, "k09-ingest", "k09"),
	}
}
