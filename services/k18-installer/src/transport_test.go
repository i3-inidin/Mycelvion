// Tests of the configuration for the server of the event transport.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// configure starts the program with the given options, compares what it returns, and gives back what it says.
// K22 is at an address at which nobody answers: the server needs its configuration before anything runs.
func (s *stage) configure(expected int, options ...string) string {
	s.t.Helper()
	s.units = map[string][]string{"k22": {s.nobody()}}
	var output, problems bytes.Buffer
	arguments := append(append([]string{"transport"}, options...), s.description())
	if returned := run(s.t.Context(), arguments, &output, &problems); returned != expected {
		s.t.Errorf("the program returned %d instead of %d\n%s%s", returned, expected, &output, &problems)
	}
	return output.String() + problems.String()
}

// text returns the content of a file.
func text(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path) //nolint:gosec // a file of the test
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestTransportWritesTheRightsOfEveryUnit(t *testing.T) {
	s, path := newStage(t), filepath.Join(t.TempDir(), "nats.json")
	options := []string{
		"-output", path, "-certificate", "/run/identity.pem", "-key", "/run/identity.pem",
		"-anchor", "/run/anchors.pem", "-store", "/data", "-package",
	}
	first := append(options, release(t, "k13-acceptor"))
	contains(t, s.configure(pass, first...), "Rights on the event transport of the installation test\n",
		", program development, package ", "made       configuration "+path+"\n")
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 1 {
		t.Errorf("there are %d files, %v", len(left), err)
	}
	written := text(t, path)
	place := "k13." + transport.Durable("k14", "mycelvion.k13.checkpoints")
	contains(t, written, `"spiffe://test/k18-setup"`, `"spiffe://test/k13-acceptor"`, `"spiffe://test/k14"`,
		`"mycelvion.k13.checkpoints"`, `"$JS.API.CONSUMER.MSG.NEXT.`+place+`"`, `"/run/anchors.pem"`)
	contains(t, s.configure(pass, first...), "right      configuration "+path+"\n")

	// Another release has another unit in the place of the first one.
	contains(t, s.configure(fail, append(options, release(t, "k13-checkpoint"))...),
		"different  configuration "+path+"\n", "spiffe://test/k13-checkpoint is missing\n",
		"spiffe://test/k13-acceptor has rights, but nobody needs them\n", "left as it is")
	if text(t, path) != written {
		t.Error("the file has changed")
	}
}

func TestTransportNeedsToKnowTheServer(t *testing.T) {
	s := newStage(t)
	var options []string
	for _, each := range []struct{ sentence, option, value string }{
		{"the option -package is missing", "-package", release(t, "k13-acceptor")},
		{"the option -output is missing", "-output", s.file("nats.conf", []byte("port: 4222\n"))},
		{"the option -certificate is missing", "-certificate", "/run/identity.pem"},
		{"the option -key is missing", "-key", "/run/identity.pem"},
		{"the option -anchor is missing", "-anchor", "/run/anchors.pem"},
		{"the option -store is missing", "-store", "/data"},
	} {
		contains(t, s.configure(notDone, options...), each.sentence)
		options = append(options, each.option, each.value)
	}
	contains(t, s.configure(notDone, options...), "is no configuration that this program has written")
	contains(t, s.configure(notDone, append(options, "-output", nowhere)...), "event transport: ")
	contains(t, s.configure(notDone, append(options, "-package", t.TempDir())...), "the descriptions of the units: ")
}
