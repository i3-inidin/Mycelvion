// Tests of what no unit needs.

package databases_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
)

// The tests share the server, so this one looks only for its own names.
func TestUnneededNamesWhatNoUnitNeeds(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	for _, workload := range []string{"k06-first", "k06-old"} {
		prepare(t, connection, workload, directory)
	}
	for _, statement := range []string{
		"CREATE ROLE k06_replica LOGIN REPLICATION", "CREATE ROLE k06_guest LOGIN", "CREATE ROLE k06_group",
		"GRANT CONNECT ON DATABASE k06_first TO k06_group", "GRANT k06_group TO k06_guest",
	} {
		if _, err := connection.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	items, err := databases.Unneeded(t.Context(), connection, []string{"k06-first"}, []string{"k06_replica"})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, item := range items {
		if strings.Contains(item.Name, " k06_") {
			said = append(said, item.String())
		}
		if strings.HasSuffix(item.Name, " postgres") || strings.Contains(item.Name, " template") {
			t.Errorf("it names what belongs to the server: %s", item)
		}
	}
	const nobody = ": different (no unit of this release needs it)"
	expected := []string{"login k06_guest" + nobody, "login k06_old" + nobody, "database k06_old" + nobody}
	if !slices.Equal(said, expected) {
		t.Errorf("it says %q", said)
	}
	const visitor = `database k06_first: different (the login "k06_guest" may connect to it)`
	if said := prepare(t, connection, "k06-first", directory); !strings.Contains(said, visitor) {
		t.Errorf("with a guest:\n%s", said)
	}
}
