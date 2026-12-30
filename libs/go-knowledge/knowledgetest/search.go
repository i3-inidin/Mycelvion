// The full-text index: OpenSearch as services/k09-search describes it, with less memory.

package knowledgetest

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	// Search is the name of the full-text index.
	Search = "k09-search"

	opensearch = "opensearchproject/opensearch:3.10.1" +
		"@sha256:e4376b22e50c281676aba06a35eefcb28c6481d956ac751c71f2a4551eb4a108"
	// searching is the configuration of the index.
	searching = `cluster.name: k09-search
network.host: 0.0.0.0
discovery.type: single-node
plugins.security.disabled: true
path.logs: /tmp/logs
node.store.allow_mmap: false
action.auto_create_index: "-k09.*,+*"
indices.query.bool.max_clause_count: 8192
`
)

// StartSearch runs the index behind its companion and returns the setting with which a unit of K09
// reaches it.
func StartSearch(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	program := launch(t, Search, "/", containertest.Program{
		Image: opensearch, Port: 9200, Files: map[string][]byte{"opensearch.yml": []byte(searching)},
		Options: confined("1000:1000",
			"--volume", "/usr/share/opensearch/data",
			"--env", "OPENSEARCH_JAVA_OPTS=-Xms512m -Xmx512m -Dorg.bouncycastle.native.cpu_variant=java",
		),
		Arguments: []string{"bash", "-c", "cp -r config /tmp/config && cp /input/opensearch.yml /tmp/config/" +
			" && sed -i /gc.log/d /tmp/config/jvm.options && OPENSEARCH_PATH_CONF=/tmp/config exec opensearch"},
	})
	return map[string]string{
		"K09_SEARCH_ADDRESS": installation.Program(Search, program.Address, "k09-ingest", "k09"),
	}
}
