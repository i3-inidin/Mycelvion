// The extraction of texts: Apache Tika as services/k09-extraction describes it.

package knowledgetest

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	// Extraction is the name of the program that reads texts.
	Extraction = "k09-extraction"

	tika = "apache/tika:4.3.0-1@sha256:12c38d08541b5cfc5b2da7c1da8f561444fefed96a34ced42d3241c98f073864"
	// reading is the configuration of the program.
	reading = `{
  "server": {"endpoints": ["rmeta", "version"], "maxRequestSizeBytes": 67108864},
  "pipes": {"numClients": 2, "forkedJvmArgs": ["-Xmx512m"], "maxWaitForClientMillis": 30000},
  "parse-context": {
    "embedded-limits": {"maxDepth": 10, "maxCount": 1000},
    "output-limits": {"writeLimit": 10000000},
    "timeout-limits": {"totalTaskTimeoutMillis": 90000, "progressTimeoutMillis": 60000},
    "temp-limits": {"maxTempBytes": 268435456},
    "exception-reporting": {"level": "MESSAGE_REDACTED", "maxLength": 2000}
  }
}`
)

// StartExtraction runs the program behind its companion and returns the setting with which the unit
// k09-ingest reaches it.
func StartExtraction(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	program := launch(t, Extraction, "/version", containertest.Program{
		Image: tika, Port: 9998, Files: map[string][]byte{"tika-config.json": []byte(reading)},
		Options: confined("35002:35002"), Arguments: []string{"-c", "/input/tika-config.json"},
	})
	return map[string]string{
		"K09_EXTRACTION_ADDRESS": installation.Program(Extraction, program.Address, "k09-ingest"),
	}
}
