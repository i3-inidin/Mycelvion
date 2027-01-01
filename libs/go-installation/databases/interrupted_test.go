// Tests of a preparation that goes on after another one has ended in the middle.

package databases_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
)

// keep writes the file with the password of a unit and returns its path.
func keep(t *testing.T, directory, workload, text string, rights os.FileMode) string {
	t.Helper()
	path := filepath.Join(directory, workload, "password")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, rights); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPrepareGoesOnWhereItWasInterrupted(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	path := keep(t, directory, "k05-second", strings.Repeat("0a", 32)+"\n", 0o600)
	if said := prepare(t, connection, "k05-second", directory); strings.Count(said, ": made") != 2 {
		t.Errorf("with a file and no login:\n%s", said)
	}
	if _, err := connection.Exec(t.Context(), "DROP DATABASE k05_second"); err != nil {
		t.Fatal(err)
	}
	const again = "login k05_second: right\ndatabase k05_second: made"
	if said := prepare(t, connection, "k05-second", directory); said != again {
		t.Errorf("without the database:\n%s", said)
	}

	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // this is what the test is about
		t.Fatal(err)
	}
	const open = "login k05_second: different (everybody on this machine can read the file with its password)"
	if said := prepare(t, connection, "k05-second", directory); !strings.Contains(said, open) {
		t.Errorf("with a file for everybody:\n%s", said)
	}
}

// Nobody can say of such a file that it has a password that only the installer and its units know.
func TestANewLoginGetsOnlyAPasswordOfThisPackage(t *testing.T) {
	connection, whole := server(t), strings.Repeat("0a", 32)
	for name, file := range map[string]struct {
		text   string
		rights os.FileMode
	}{
		"empty": {"", 0o600}, "half": {whole[:20], 0o600}, "by hand": {"somebody thought of it", 0o600},
		"for the group": {whole, 0o640}, "for everybody": {whole, 0o604},
	} {
		directory := t.TempDir()
		path := keep(t, directory, "k05-thirteenth", file.text, file.rights)
		items, err := databases.Prepare(t.Context(), connection, []string{"k05-thirteenth"}, directory)
		if !errors.Is(err, databases.ErrFileUnfit) || len(items) != 0 || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: it has made %v, %v", name, items, err)
		}
		if file.text != "" && err != nil && strings.Contains(err.Error(), file.text) {
			t.Errorf("%s: the error contains the password", name)
		}
	}
	var made int
	if err := connection.QueryRow(t.Context(), "SELECT count(*) FROM pg_roles WHERE rolname = 'k05_thirteenth'").
		Scan(&made); err != nil || made != 0 {
		t.Errorf("there are %d logins, %v", made, err)
	}
}

// Who may write into the directory must not choose the password of a login.
func TestANewLoginGetsNoPasswordOfSomebodyElse(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the files of the system belong to this user")
	}
	connection, directory := server(t), t.TempDir()
	path := filepath.Join(directory, "k05-fifteenth", "password")
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", path); err != nil {
		t.Fatal(err)
	}
	items, err := databases.Prepare(t.Context(), connection, []string{"k05-fifteenth"}, directory)
	if !errors.Is(err, databases.ErrFileUnfit) || len(items) != 0 ||
		!strings.Contains(err.Error(), path+" belongs to somebody else") {
		t.Errorf("it has made %v, %v", items, err)
	}
}

func TestPrepareStopsWithoutTheFileOfALogin(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	prepare(t, connection, "k05-fourth", directory)
	other := t.TempDir()
	items, err := databases.Prepare(t.Context(), connection, []string{"k05-fifth", "k05-fourth", "k05-sixth"}, other)
	if !errors.Is(err, databases.ErrFileMissing) || !strings.Contains(err.Error(), "database of k05-fourth: ") {
		t.Errorf("the error is %v", err)
	}
	if len(items) != 2 || items[0].State != installation.Made {
		t.Errorf("before that it has done %v", items)
	}
	if _, err := os.Stat(filepath.Join(other, "k05-fourth")); !os.IsNotExist(err) {
		t.Errorf("there is a new password: %v", err)
	}
	keep(t, other, "k05-fourth", "\n", 0o600)
	_, err = databases.Prepare(t.Context(), connection, []string{"k05-fourth"}, other)
	if !errors.Is(err, databases.ErrFileMissing) || !strings.Contains(err.Error(), "password is empty") {
		t.Errorf("with an empty file: %v", err)
	}
}

// Whoever reads the items has to learn of the database, although nobody could try the login.
func TestPrepareNamesANewDatabaseAlsoAfterAnError(t *testing.T) {
	connection, directory := server(t), t.TempDir()
	prepare(t, connection, "k05-fourteenth", directory)
	for _, statement := range []string{
		"DROP DATABASE k05_fourteenth", "ALTER ROLE k05_fourteenth CONNECTION LIMIT 0",
	} {
		if _, err := connection.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	items, err := databases.Prepare(t.Context(), connection, []string{"k05-fourteenth"}, directory)
	if err == nil || !strings.Contains(err.Error(), "database of k05-fourteenth: try the login: ") {
		t.Errorf("the error is %v", err)
	}
	if len(items) != 1 || items[0].String() != "database k05_fourteenth: made" {
		t.Errorf("it says %v", items)
	}
}
