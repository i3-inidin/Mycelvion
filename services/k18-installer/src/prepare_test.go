// Tests of the preparation with a real event transport.

package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

const (
	setup      = "k18-setup"
	repository = "../../.."
)

// release writes the part of a package that says what the units need: one unit that publishes, and another
// one that follows it. A package has contracts of services and of libraries, and the program refuses one in
// which either is missing.
func release(t *testing.T) string {
	t.Helper()
	const (
		contract = "services/k13-acceptor/src/api/generated/k13.events.v1.json"
		library  = "libs/go-trust/evidence/generated/k13.event-types.v1.json"
		rules    = "contracts/k03-policies/default.cedar"
	)
	files := fstest.MapFS{
		"services/k13-acceptor/unit.json": {Data: []byte(`{"unit": "k13-acceptor", "workload": "k13-acceptor",
			"provides": [], "calls": [], "publishes": "k13.events.v1"}`)},
		"services/k14-halt/unit.json": {Data: []byte(`{"unit": "k14-halt", "workload": "k14", "provides": [],
			"calls": [], "follows": [{"contract": "k13.events.v1", "subject": "mycelvion.k13.checkpoints"}]}`)},
	}
	for _, name := range []string{contract, library, rules} {
		text, err := fs.ReadFile(os.DirFS(repository), name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: text}
	}
	directory := t.TempDir()
	if err := os.CopyFS(directory, files); err != nil {
		t.Fatal(err)
	}
	return directory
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

func TestPrepareMakesTheStreamsThatUnitsNeed(t *testing.T) {
	s, directory := newStage(t), release(t)
	s.name = setup
	needed, err := installation.Load(os.DirFS(directory))
	if err != nil {
		t.Fatal(err)
	}
	server := eventstest.Start(t, s.Installation, needed.Events()...)
	s.events = server.Address
	options := []string{
		"-package", directory, "-state", filepath.Join(t.TempDir(), "identity.pem"),
		"-stream-bytes", strconv.FormatInt(eventstest.Limits().Bytes, 10),
	}
	place := "consumer " + transport.Durable("k14", "mycelvion.k13.checkpoints") + " of stream k13\n"

	contains(t, s.prepare(pass, options...),
		"Preparation of the installation test\n", ", program development, package "+directory+"\n",
		"With the event transport at "+server.Address+"\n\n",
		"right      stream k13\n", "right      "+place, "Made: 0. Right: 2. Different: 0.\n")

	if err := server.Connect(t, setup).DeleteStream(t.Context(), "k13"); err != nil {
		t.Fatal(err)
	}
	contains(t, s.prepare(pass, options...),
		"made       stream k13\n", "made       "+place, "Made: 2. Right: 0. Different: 0.\n")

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
func TestPrepareNeedsTheCredentialOnlyWhenTheServerAnswers(t *testing.T) {
	s, directory := newStage(t), release(t)
	s.name, s.events = setup, strings.TrimPrefix(s.nobody(), "https://")
	contains(t, s.prepare(notDone, "-package", directory), "mycelvion-installer: the event transport: ",
		"the credential is still good")
	s.events = s.silent()
	contains(t, s.prepare(notDone, "-package", directory), "Made: 0. Right: 0. Different: 0.\n",
		"mycelvion-installer: the event transport: ", "the next start needs a new credential")
	contains(t, s.prepare(notDone, "-package", directory), "the program has no certificate: ")
}

func TestPrepareGoesOnWithTheCertificateOfBefore(t *testing.T) {
	s := newStage(t)
	s.name, s.events = setup, s.silent()
	options := []string{"-package", release(t), "-state", filepath.Join(t.TempDir(), "identity.pem")}
	for range 2 {
		if said := s.prepare(notDone, options...); strings.Contains(said, "credential") ||
			!strings.Contains(said, "mycelvion-installer: the event transport: ") {
			t.Errorf("with a file for the certificate:\n%s", said)
		}
	}
}

func TestPrepareNeedsToKnowWhatTheUnitsNeed(t *testing.T) {
	s := newStage(t)
	contains(t, s.prepare(notDone), "the option -package is missing")
	contains(t, s.prepare(notDone, "-package", "."), "does not say where the event transport answers")
	s.events = "events.test:4222"
	for sentence, option := range map[string][]string{
		"the descriptions of the units: ":     nil,
		"by 1 or by 3 servers":                {"-replicas", "2"},
		"a stream needs a largest size":       {"-stream-bytes", "0"},
		"events stay for at least 1h0m0s":     {"-retention", "1m"},
		"flag provided but not defined: -now": {"-now"},
	} {
		contains(t, s.prepare(notDone, append([]string{"-package", "."}, option...)...), sentence)
	}
}
