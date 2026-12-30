package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/signed/signedtest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree/treetest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

const (
	person    = "p-01h2xcejqtf2nbrexx3vqjhp41"
	assistant = "s-k05"
	// refusal is the type of the entry about a refused call.
	refusal = "system.refused"
	// patience bounds how long a test waits for the unit to notice something.
	patience = 60 * time.Second
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// acceptor is a unit with a database and a volume that it keeps over a restart.
type acceptor struct {
	*trusttest.Unit

	t      *testing.T
	kernel *trusttest.Kernel
	// signed stands in for k13-checkpoint.
	signed   *signedtest.Register
	settings map[string]string
}

// prepare returns a unit that has not started yet.
func prepare(t *testing.T) *acceptor {
	t.Helper()
	kernel := trusttest.New(t)
	settings := storetest.Settings(t, kernel.Installation)
	settings["LOG_DIR"] = treetest.Volume(t)
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1" // nobody: entries are taken without the event transport
	register := signedtest.New(t, kernel)
	settings["K13_CHECKPOINT_ADDRESS"] = register.Address
	return &acceptor{t: t, kernel: kernel, signed: register, settings: settings}
}

// start returns a unit that is ready.
func start(t *testing.T) *acceptor {
	t.Helper()
	made := prepare(t)
	made.run()
	made.Address()
	return made
}

// run starts the unit with what it has written before.
func (a *acceptor) run() {
	a.Unit = a.kernel.Start(component(), a.settings)
}

// end stops the unit.
func (a *acceptor) end() {
	a.t.Helper()
	if err := a.Stop(); err != nil {
		a.t.Fatalf("the unit ended with %v", err)
	}
}

// client returns a client of a component. It does not wait until the unit is ready.
func (a *acceptor) client(workload string, tokens client.Tokens) *client.Client {
	a.t.Helper()
	address := "https://" + a.Log.Attribute(a.t, "ready", "address")
	return a.kernel.Client(workload, evidence.Provider(address), tokens)
}

// writer returns what a component writes its entries with.
func (a *acceptor) writer(workload string, tokens client.Tokens) *evidence.Writer {
	a.t.Helper()
	return evidence.NewWriter(workload, a.client(workload, tokens), servicetest.Catalogue(a.t, workload))
}

// volume returns the directory of the log.
func (a *acceptor) volume() *os.Root {
	a.t.Helper()
	root, err := os.OpenRoot(a.settings["LOG_DIR"])
	if err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() { _ = root.Close() })
	return root
}

// entries returns what is in the log of a unit that has ended.
func (a *acceptor) entries() []entry.Entry {
	a.t.Helper()
	log, err := tree.Open(a.settings["LOG_DIR"], epoch)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	size, err := log.Size(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	contents, err := log.Read(a.t.Context(), chain.Section{First: 0, Count: size})
	if err != nil {
		a.t.Fatal(err)
	}
	found := make([]entry.Entry, len(contents))
	for index, content := range contents {
		if found[index], err = entry.Parse(content); err != nil {
			a.t.Fatal(err)
		}
	}
	return found
}

// question is an entry of K05.
func question(key, channel string) evidence.Entry {
	return evidence.Entry{Type: "f.question", Key: key, Fields: map[string]any{"channel": channel}}
}

// codeOf returns the code K13 answered with, or an empty text.
func codeOf(err error) string {
	if received, answered := client.Received(err); answered {
		return received.Code
	}
	return ""
}

// until repeats an attempt until it returns a text or the test has waited too long.
func until(t *testing.T, wanted string, attempt func() string) {
	t.Helper()
	var last string
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if last = attempt(); last == wanted {
			return
		}
	}
	t.Fatalf("still %q, not %q", last, wanted)
}

func TestEntriesKeepTheirPlacesOverARestart(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	writer := unit.writer("k05", nil)
	first, err := writer.Write(ctx, question("a", "web"))
	if err != nil || first.Sequence != 0 {
		t.Fatalf("first entry at %d, %v", first.Sequence, err)
	}
	batch, err := writer.WriteAll(ctx, []evidence.Entry{
		question("b", "web"), question("a", "web"), question("c", "rest"),
	})
	if err != nil || batch[0].Sequence != 1 || batch[1] != first || batch[2].Sequence != 2 {
		t.Fatalf("batch at %v, %v", batch, err)
	}
	unit.end()
	unit.run()
	unit.Address()
	writer = unit.writer("k05", nil)
	if again, err := writer.Write(ctx, question("a", "web")); err != nil || again != first {
		t.Errorf("repeated after the restart: %v, %v", again, err)
	}
	if _, err := writer.Write(ctx, question("a", "teams")); codeOf(err) != "k13.conflict.idempotency" {
		t.Errorf("other content under a used key: %v", err)
	}
	if next, err := writer.Write(ctx, question("d", "web")); err != nil || next.Sequence != 3 {
		t.Errorf("next entry at %d, %v", next.Sequence, err)
	}
	unit.end()
	chained(t, unit.entries(), 4)
}

// chained checks the number of entries and that each names the one before it.
func chained(t *testing.T, stored []entry.Entry, count int) {
	t.Helper()
	if len(stored) != count {
		t.Fatalf("%d entries, expected %d", len(stored), count)
	}
	previous := entry.Empty
	for index, each := range stored {
		if each.Previous != previous {
			t.Errorf("entry %d does not name the one before it", index)
		}
		content, err := each.Canonical()
		if err != nil {
			t.Fatal(err)
		}
		previous = entry.Leaf(content)
	}
}

func TestPrincipalAndAreaComeFromTheToken(t *testing.T) {
	unit := start(t)
	claims := callctx.Token{Subject: person, Actor: &callctx.Actor{Subject: assistant}, Area: "sales"}
	call := callctx.NewCall("answer")
	call.Token = &claims
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	if _, err := unit.writer("k05", unit.kernel.Issuer.Session(claims)).Write(ctx, question("a", "web")); err != nil {
		t.Fatal(err)
	}
	unit.end()
	stored := unit.entries()[0]
	if stored.Principal != person || stored.Actor != assistant || stored.Area != "sales" ||
		stored.Purpose != "answer" || stored.Run != call.Run {
		t.Errorf("entry %+v", stored)
	}
}

func TestWhatIsRefusedLeavesATrace(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	send := func(workload, kind, field string) error {
		_, err := unit.client(workload, nil).Call(ctx, "writeEntry", client.Input{
			Header: http.Header{"Idempotency-Key": {"a"}},
			Body:   map[string]any{"type": kind, "version": 1, "fields": map[string]any{field: "web"}},
		}, nil)
		return err
	}
	err := send("k09", "f.question", "channel")
	received, _ := client.Received(err)
	if received == nil || received.Code != "k13.forbidden.denied" || received.Evidence == nil {
		t.Fatalf("another component's type: %v", err)
	}
	if err := send("k05", "f.question", "name"); codeOf(err) != "k13.invalid.field" {
		t.Errorf("unknown field: %v", err)
	}
	unit.end()
	stored := unit.entries()
	if len(stored) != 1 || stored[0].Type != refusal || stored[0].Source != "spiffe://test/k13" ||
		!strings.Contains(string(stored[0].Fields), `"caller":"k09"`) {
		t.Errorf("log %+v", stored)
	}
}

func TestWithoutDatabaseOrVolumeNothingIsConfirmed(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	writer := unit.writer("k05", nil)
	write := func(key string) func() string {
		return func() string {
			if _, err := writer.Write(ctx, question(key, "web")); err != nil {
				return codeOf(err)
			}
			return "written"
		}
	}
	storetest.Outage(t, func() {
		until(t, "k13.halted.log", write("a"))
		if unit.Report().Ready {
			t.Error("the unit looks ready without its database")
		}
	})
	until(t, "written", write("a"))

	volume := unit.volume()
	err := errors.Join(volume.Rename("epoch-1/tile", "aside"), volume.WriteFile("epoch-1/tile", nil, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	until(t, "k13.halted.log", write("b"))
	if err := errors.Join(volume.Remove("epoch-1/tile"), volume.Rename("aside", "epoch-1/tile")); err != nil {
		t.Fatal(err)
	}
	until(t, "written", write("b"))
	unit.end()
	chained(t, unit.entries(), 2)
}

func TestAChangedEntryHaltsTheUnit(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	if _, err := unit.writer("k05", nil).Write(ctx, question("a", "web")); err != nil {
		t.Fatal(err)
	}
	unit.end()
	const bundle = "epoch-1/tile/entries/000.p/1"
	content, err := unit.volume().ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(content), `"web"`, `"wep"`, 1)
	if err := unit.volume().WriteFile(bundle, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	unit.run()
	writer := unit.writer("k05", nil)
	until(t, "k13.halted.consistency", func() string {
		_, err := writer.Write(ctx, question("b", "web"))
		return codeOf(err)
	})
	if report := unit.Report(); report.Ready || !strings.Contains(strings.Join(report.Reasons, " "), "consistency") {
		t.Errorf("report %+v", report)
	}
}

func TestTheUnitStartsAndWorksWithoutK02(t *testing.T) {
	unit := prepare(t)
	unit.settings["K02_ADDRESS"] = "https://127.0.0.1:1"
	unit.run()
	unit.Address()
	ctx, cancel := context.WithTimeout(servicetest.Run(t), patience)
	defer cancel()
	if _, err := unit.writer("k02", nil).Write(ctx, evidence.Entry{
		Type: refusal, Fields: map[string]any{"operation": "token", "code": "k02.forbidden.denied"}, Principal: person,
	}); err != nil {
		t.Error(err)
	}
}
