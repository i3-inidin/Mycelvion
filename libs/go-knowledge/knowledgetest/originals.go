// The store for originals: Garage with one node, one bucket and one access key.

package knowledgetest

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	// Originals is the name of the store.
	Originals = "k09-originals"

	garage = "dxflrs/garage:v2.6.0@sha256:4b5a318fc9fe2fbec5d3af590eeafe05d83492e6411266fa0b9e215c20264013"
	// layout is the configuration of the store; the placeholder is what its nodes would share.
	layout = `metadata_dir = "/data/metadata"
data_dir = "/data/content"
db_engine = "sqlite"
replication_factor = 1
rpc_bind_addr = "127.0.0.1:3901"
rpc_public_addr = "127.0.0.1:3901"
rpc_secret = "%s"
[s3_api]
s3_region = "garage"
api_bind_addr = "0.0.0.0:3900"
`
)

// access is how the tests of this process use the bucket.
var access = struct{ id, proof string }{"GK" + random(16), random(32)}

// StartOriginals runs the store behind its companion and returns the settings with which a unit of K09
// reaches it.
func StartOriginals(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	program := launch(t, Originals, "/", containertest.Program{
		Image: garage, Port: 3900,
		Files: map[string][]byte{"garage.toml": fmt.Appendf(nil, layout, random(32))},
		Options: []string{
			"--volume", "/data", "--env", "GARAGE_CONFIG_FILE=/input/garage.toml",
			"--env", "GARAGE_DEFAULT_BUCKET=originals", "--env", "GARAGE_DEFAULT_ACCESS_KEY=" + access.id,
			"--env", "GARAGE_DEFAULT_SECRET_KEY=" + access.proof,
		},
		Arguments: []string{"/garage", "server", "--single-node", "--default-bucket"},
	})
	file := filepath.Join(t.TempDir(), "originals")
	if err := os.WriteFile(file, []byte(access.proof+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"K09_ORIGINALS_ADDRESS": installation.Program(Originals, program.Address, "k09-ingest", "k09"),
		"ORIGINALS_ACCESS_ID":   access.id, "ORIGINALS_ACCESS_FILE": file,
	}
}

// random returns random bytes in hexadecimal form.
func random(size int) string {
	data := make([]byte, size)
	_, _ = rand.Read(data) // never fails
	return hex.EncodeToString(data)
}
