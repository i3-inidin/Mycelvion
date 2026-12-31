// Package enginetest gives tests a real engine: the version of Temporal that services/k07-temporal names,
// with its data in a file, behind a companion as in a real installation. Docker must be on the machine;
// without it the tests fail.
package enginetest

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	sdklog "go.temporal.io/sdk/log"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

const (
	workload  = "k07-temporal"
	startWait = time.Minute
	pause     = 200 * time.Millisecond
	answer    = 2 * time.Second
)

//go:embed server.yaml
var configuration []byte

// Engine is a server that runs until the test ends. It keeps its data when the test stops it.
type Engine struct {
	*containertest.Container
	// Settings are those with which a unit reaches it.
	Settings map[string]string
}

// Start runs an engine for K07 in an installation and waits until it answers.
func Start(t *testing.T, installation *servicetest.Installation) *Engine {
	t.Helper()
	container, err := containertest.Run(containertest.Program{
		Image: image(t), Port: 7233, Files: map[string][]byte{"server.yaml": configuration},
		Arguments: []string{"temporal-server", "--config-file", "/input/server.yaml", "--allow-no-auth", "start"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := container.Remove(); err != nil {
			t.Error(err)
		}
	})
	started := &Engine{Container: container}
	started.Wait(t)
	started.Settings = map[string]string{
		"K07_TEMPORAL_ADDRESS": installation.Program(workload, container.Address, "k07"), "START_WAIT": "1m",
	}
	return started
}

// Wait returns when the engine answers.
func (e *Engine) Wait(t *testing.T) {
	t.Helper()
	var last error
	for end := time.Now().Add(startWait); time.Now().Before(end); time.Sleep(pause) {
		opened, err := e.open(t.Context(), "default")
		if err == nil {
			opened.Close()
			return
		}
		last = err
	}
	t.Fatalf("the engine does not answer: %v\n%s", last, e.Log())
}

// open connects without the companion.
func (e *Engine) open(ctx context.Context, namespace string) (client.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, answer)
	defer cancel()
	return client.DialContext(ctx, client.Options{
		HostPort: e.Address, Namespace: namespace,
		Logger: sdklog.NewStructuredLogger(slog.New(slog.DiscardHandler)),
	})
}

// End waits until a run is over for the engine.
func (e *Engine) End(t *testing.T, namespace, id string) {
	t.Helper()
	opened, err := e.open(t.Context(), namespace)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	ctx, cancel := context.WithTimeout(t.Context(), startWait)
	defer cancel()
	if err := opened.GetWorkflow(ctx, id, "").Get(ctx, nil); err != nil {
		t.Fatalf("the run does not end: %v\n%s", err, e.History(t.Context(), namespace, id))
	}
}

// History says what the engine knows about a run, and shows the end of its log: for a test that fails.
func (e *Engine) History(ctx context.Context, namespace, id string) string {
	opened, err := e.open(ctx, namespace)
	if err != nil {
		return err.Error() + "\n" + e.Log()
	}
	defer opened.Close()
	var told strings.Builder
	events := opened.GetWorkflowHistory(ctx, id, "", false, enums.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	for events.HasNext() {
		event, err := events.Next()
		if err != nil {
			fmt.Fprintln(&told, err)
			break
		}
		fmt.Fprintln(&told, event.GetEventTime().AsTime().Format(time.StampMilli), event.GetEventType())
	}
	if known, err := opened.DescribeWorkflow(ctx, id, ""); err != nil {
		fmt.Fprintln(&told, err)
	} else {
		fmt.Fprintln(&told, "calls that are open:", known.RawResponse.GetPendingActivities())
	}
	return told.String() + e.Log()
}

// image returns the image that the installation runs, so that the tests always have the same version.
func image(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..", workload, "unit.json")
	text, err := os.ReadFile(path) //nolint:gosec // a file of this repository
	if err != nil {
		t.Fatal(err)
	}
	var described struct {
		Program struct {
			Image string `json:"image"`
		} `json:"program"`
	}
	if err := json.Unmarshal(text, &described); err != nil {
		t.Fatal(err)
	}
	return described.Program.Image
}
