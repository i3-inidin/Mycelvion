// Tests of the preparation with a real database server and a real event transport.

package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-installation/databases"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

const (
	setup      = "k18-setup"
	repository = "../../.."
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// release writes the part of a package that says what the units need: one unit with this name that has a
// database and publishes, and another one that follows it. A package has contracts of services and of libraries,
// and the program refuses one in which either is missing.
func release(t *testing.T, name string) string {
	t.Helper()
	const (
		contract = "services/k13-acceptor/src/api/generated/k13.events.v1.json"
		library  = "libs/go-trust/evidence/generated/k13.event-types.v1.json"
		rules    = "contracts/k03-policies/default.cedar"
	)
	files := fstest.MapFS{
		"services/" + name + "/unit.json": {Data: []byte(`{"unit": "` + name + `", "workload": "` + name + `",
			"provides": [], "calls": [], "publishes": "k13.events.v1", "database": true}`)},
		"services/k14-halt/unit.json": {Data: []byte(`{"unit": "k14-halt", "workload": "k14", "provides": [],
			"calls": [], "follows": [{"contract": "k13.events.v1", "subject": "mycelvion.k13.checkpoints"}]}`)},
	}
	for _, each := range []string{contract, library, rules} {
		text, err := fs.ReadFile(os.DirFS(repository), each)
		if err != nil {
			t.Fatal(err)
		}
		files[each] = &fstest.MapFile{Data: text}
	}
	directory := t.TempDir()
	if err := os.CopyFS(directory, files); err != nil {
		t.Fatal(err)
	}
	return directory
}

// servers says where the servers of the installation are: the database server of the tests, and an event
// transport at this address. It returns the options for the logins. All tests share the database server, so what
// is made for this unit goes again after the test.
func (s *stage) servers(workload, events string) (options []string) {
	s.t.Helper()
	address, password := storetest.Administrator(s.t, s.Installation)
	s.name, s.database, s.events = setup, address, events
	s.execute = s.administrator(address, password)
	s.t.Cleanup(func() {
		name := databases.Name(workload)
		s.execute("DROP DATABASE IF EXISTS "+name, "DROP ROLE IF EXISTS "+name)
	})
	return []string{
		"-passwords", filepath.Join(s.t.TempDir(), "passwords"),
		"-database-password", s.file("administrator", []byte(password+"\n")),
	}
}

// administrator returns what carries out statements as the administrator of the database server, until the test
// has ended.
func (s *stage) administrator(address, password string) func(statements ...string) {
	s.t.Helper()
	ctx := context.WithoutCancel(s.t.Context())
	connection, err := databases.Connect(ctx, databases.Administrator{
		Address: address, User: "postgres", Password: password,
	}, s.Identity(setup).ClientTLS("k18-database"))
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = connection.Close(ctx) })
	return func(statements ...string) {
		s.t.Helper()
		for _, each := range statements {
			if _, err := connection.Exec(ctx, each); err != nil {
				s.t.Errorf("%s: %v", each, err)
			}
		}
	}
}

// nowhere returns host and port at which nobody answers.
func (s *stage) nowhere() string {
	return strings.TrimPrefix(s.nobody(), "https://")
}

// prepare starts the program with the given options, compares what it returns, and gives back what it says.
func (s *stage) prepare(expected int, options ...string) string {
	s.t.Helper()
	arguments := append([]string{"prepare", "-bundle-key", s.key, "-credential", s.credential}, options...)
	var output, problems bytes.Buffer
	if returned := run(s.t.Context(), append(arguments, s.description()), &output, &problems); returned != expected {
		s.t.Errorf("the program returned %d instead of %d\n%s%s", returned, expected, &output, &problems)
	}
	return output.String() + problems.String()
}

// contains checks that a text has all these parts.
func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("there is no %q in\n%s", part, text)
		}
	}
}

func TestPrepareMakesWhatUnitsNeed(t *testing.T) {
	s, directory := newStage(t), release(t, "k13-acceptor")
	needed, err := installation.Load(os.DirFS(directory))
	if err != nil {
		t.Fatal(err)
	}
	server := eventstest.Start(t, s.Installation, needed.Events()...)
	passwords := s.servers("k13-acceptor", server.Address)
	options := append([]string{
		"-package", directory, "-state", filepath.Join(t.TempDir(), "identity.pem"),
		"-stream-bytes", strconv.FormatInt(eventstest.Limits().Bytes, 10),
	}, passwords...)
	place := "consumer " + transport.Durable("k14", "mycelvion.k13.checkpoints") + " of stream k13\n"

	contains(t, s.prepare(pass, options...),
		"Preparation of the installation test\n", ", program development, package "+directory+"\n",
		"With the database server at "+s.database+"\nWith the event transport at "+server.Address+"\n\n",
		"made       login k13_acceptor\n", "made       database k13_acceptor\n",
		"right      rights on the event transport\n", "right      stream k13\n", "right      "+place,
		"Made: 2. Right: 3. Different: 0.\n")

	if err := server.Connect(t, setup).DeleteStream(t.Context(), "k13"); err != nil {
		t.Fatal(err)
	}
	contains(t, s.prepare(pass, options...),
		"right      login k13_acceptor\n", "right      database k13_acceptor\n",
		"made       stream k13\n", "made       "+place, "Made: 2. Right: 3. Different: 0.\n")

	contains(t, s.prepare(fail, append(options, "-retention", "2h")...),
		"different  stream k13\n", "MaxAge is 168h0m0s, not 2h0m0s", "right      "+place, "left as it is")

	if _, err := server.Connect(t, setup).CreateConsumer(t.Context(), "k13",
		jetstream.ConsumerConfig{Durable: "k05_checkpoints"}); err != nil {
		t.Fatal(err)
	}
	contains(t, s.prepare(fail, options...), "right      stream k13\n",
		"different  consumer k05_checkpoints of stream k13\n", "no unit of this release needs it\n")
}

// K22 takes the credential once, so it must not go for a server that does not run.
func TestPrepareNeedsTheCredentialOnlyWhenTheServersAnswer(t *testing.T) {
	s := newStage(t)
	options := append([]string{"-package", release(t, "k13-checkpoint")}, s.servers("k13-checkpoint", s.nowhere())...)
	const good = "nothing was made, and the credential is still good"
	contains(t, s.prepare(notDone, options...), "mycelvion-installer: the event transport: ", good)
	database := s.database
	s.database = s.nowhere()
	contains(t, s.prepare(notDone, options...), "mycelvion-installer: the database server: ",
		"\nthe event transport: ", good)

	s.database, s.events = database, s.silent()
	contains(t, s.prepare(notDone, options...), "made       login k13_checkpoint\n",
		"made       database k13_checkpoint\n", "unknown    rights on the event transport\n",
		"Made: 2. Right: 0. Different: 0. Unknown: 1.\n", "mycelvion-installer: the event transport: ",
		"the next start needs a new credential")
	contains(t, s.prepare(notDone, options...), "the program has no certificate: ")
}

func TestPrepareGoesOnWithTheCertificateOfBefore(t *testing.T) {
	s := newStage(t)
	options := append([]string{
		"-package", release(t, "k13-checkpoint"), "-state", filepath.Join(t.TempDir(), "identity.pem"),
	}, s.servers("k13-checkpoint", s.silent())...)
	for _, state := range []string{"made", "right"} {
		said := s.prepare(notDone, options...)
		contains(t, said, state+"  ", " login k13_checkpoint\n", "unknown    rights on the event transport\n",
			"mycelvion-installer: the event transport: ")
		if strings.Contains(said, "credential") {
			t.Errorf("with a file for the certificate:\n%s", said)
		}
	}
}

// The server has the rights of the release before, because nobody has sent it the signal.
func TestPrepareSaysThatTheServerHasOtherRights(t *testing.T) {
	s, directory := newStage(t), release(t, "k13-acceptor")
	before, err := installation.Load(os.DirFS(release(t, "k13-checkpoint")))
	if err != nil {
		t.Fatal(err)
	}
	server := eventstest.Start(t, s.Installation, before.Events()...)
	options := append([]string{
		"-package", directory, "-stream-bytes", strconv.FormatInt(eventstest.Limits().Bytes, 10),
	}, s.servers("k13-acceptor", server.Address)...)
	contains(t, s.prepare(fail, options...), "different  rights on the event transport\n",
		"give it to the server and send the signal HUP\n", "Made: 2. Right: 2. Different: 1.\n")
}

// A login that no unit needs, and the right of another one to come into the database of a unit.
func TestPrepareNamesOtherLogins(t *testing.T) {
	s, directory := newStage(t), release(t, "k13-acceptor")
	needed, err := installation.Load(os.DirFS(directory))
	if err != nil {
		t.Fatal(err)
	}
	options := append([]string{
		"-package", directory, "-state", filepath.Join(t.TempDir(), "identity.pem"),
		"-stream-bytes", strconv.FormatInt(eventstest.Limits().Bytes, 10),
	}, s.servers("k13-acceptor", eventstest.Start(t, s.Installation, needed.Events()...).Address)...)
	s.prepare(pass, options...)
	s.execute("CREATE ROLE replica LOGIN REPLICATION")
	t.Cleanup(func() { s.execute("DROP OWNED BY replica", "DROP ROLE replica") })
	contains(t, s.prepare(fail, options...), "different  login replica\n", "no unit of this release needs it\n",
		"right      database k13_acceptor\n")
	options = append(options, "-other-login", "replica", "-other-login", "monitoring")
	s.prepare(pass, options...)
	s.execute("GRANT CONNECT ON DATABASE k13_acceptor TO replica")
	contains(t, s.prepare(fail, options...), "different  database k13_acceptor\n",
		`the login "replica" may connect to it`)
}

func TestPrepareNeedsToKnowWhatTheUnitsNeed(t *testing.T) {
	s := newStage(t)
	login := s.file("administrator", []byte("not a password that counts\n"))
	contains(t, s.prepare(notDone), "the option -package is missing")
	contains(t, s.prepare(notDone, "-package", "."), "the option -passwords is missing")
	known := []string{"-package", ".", "-passwords", t.TempDir()}
	contains(t, s.prepare(notDone, known...), "the login of the administrator of the database server is missing")
	known = append(known, "-database-password", login)
	contains(t, s.prepare(notDone, known...), "does not say where the database server answers")
	s.database = "database.test:5432"
	contains(t, s.prepare(notDone, known...), "does not say where the event transport answers")
	s.events = "events.test:4222"
	for sentence, option := range map[string][]string{
		"the descriptions of the units: ":     nil,
		"by 1 or by 3 servers":                {"-replicas", "2"},
		"a stream needs a largest size":       {"-stream-bytes", "0"},
		"events stay for at least 1h0m0s":     {"-retention", "1m"},
		"flag provided but not defined: -now": {"-now"},
	} {
		contains(t, s.prepare(notDone, slices.Concat(known, option)...), sentence)
	}
}
