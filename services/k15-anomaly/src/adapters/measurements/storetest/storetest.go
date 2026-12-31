// Package storetest gives tests the store of K15 as it runs on the platform, with what they report to it.
// Docker must be on the machine; without it the tests fail.
package storetest

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/containertest"
)

const (
	// service is the directory of the store beside this unit.
	service   = "k15-metrics"
	startWait = 30 * time.Second
)

// Store is a running store.
type Store struct {
	// Address is the host:port of the program. In an installation a companion stands before it.
	Address string

	t *testing.T
}

// Start runs the store with the image and the configuration of its service until the test ends.
func Start(t *testing.T) *Store {
	t.Helper()
	var described struct {
		Program struct {
			Image string `json:"image"`
		} `json:"program"`
	}
	if err := json.Unmarshal(read(t, "unit.json"), &described); err != nil {
		t.Fatal(err)
	}
	container, err := containertest.Run(containertest.Program{
		Image: described.Program.Image, Port: 9090,
		Files: map[string][]byte{"prometheus.yml": read(t, "files/prometheus.yml")},
		Arguments: []string{
			"--config.file=/input/prometheus.yml", "--storage.tsdb.path=/prometheus", "--web.enable-otlp-receiver",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := container.Remove(); err != nil {
			t.Error(err)
		}
	})
	started := &Store{Address: container.Address, t: t}
	for end := time.Now().Add(startWait); !started.ready(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the store does not start\n%s", container.Log())
		}
	}
	return started
}

// read returns a file of the service of the store, which lies beside the unit of the test.
func read(t *testing.T, name string) []byte {
	t.Helper()
	for directory := ".."; len(directory) < 30; directory = path.Join(directory, "..") {
		text, err := fs.ReadFile(os.DirFS(directory), path.Join(service, name))
		if err == nil {
			return text
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	t.Fatalf("%s has no file %s", service, name)
	return nil
}

// ready reports whether the store answers.
func (s *Store) ready() bool {
	response, err := http.Get("http://" + s.Address + "/-/ready")
	if err != nil {
		return false
	}
	return response.Body.Close() == nil && response.StatusCode == http.StatusOK
}

// Number is what a unit reports of one measurement (k15.telemetry.v1).
type Number struct {
	name, unit, form string
	attributes       map[string]string
	amount           int
}

// Ready says that the unit is ready.
func Ready() Number {
	return Number{name: "ready", unit: "{unit}", form: "gauge", amount: 1}
}

// Refusals is how often agents did not get what they wanted since the start of the unit.
func Refusals(agent, tool, actionType, code string, amount int) Number {
	return Number{"refusals", "{refusal}", "sum", map[string]string{
		"agent": agent, "tool": tool, "action_type": actionType, "code": code,
	}, amount}
}

// Requests is how many requests the unit has answered with a code since its start.
func Requests(code string, amount int) Number {
	return Number{"requests.duration", "s", "histogram", map[string]string{
		"operation": "readNote", "caller": "k05", "code": code, "alert": "none",
	}, amount}
}

// Report brings the numbers of a unit at a moment to the store, in the form of OTLP. The moments of a
// test must grow: the store takes nothing that is much older than what it has.
func (s *Store) Report(at time.Time, unit string, numbers ...Number) {
	s.t.Helper()
	measurements := make([]map[string]any, 0, len(numbers))
	for _, each := range numbers {
		measurements = append(measurements, each.measurement(at, unit))
	}
	body, err := json.Marshal(map[string]any{"resourceMetrics": []any{map[string]any{
		"resource": map[string]any{"attributes": attributes(map[string]string{
			"service.name": unit, "service.instance.id": unit + "-first",
		})},
		"scopeMetrics": []any{map[string]any{"metrics": measurements}},
	}}})
	if err != nil {
		s.t.Fatal(err)
	}
	response, err := http.Post(
		"http://"+s.Address+"/api/v1/otlp/v1/metrics", "application/json", bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if said, err := io.ReadAll(response.Body); err != nil || response.StatusCode != http.StatusOK {
		s.t.Fatalf("the store answers with status %d: %s %v", response.StatusCode, said, err)
	}
}

// measurement returns the number in the form of OTLP.
func (n Number) measurement(at time.Time, unit string) map[string]any {
	point := map[string]any{
		"attributes": attributes(n.attributes), "timeUnixNano": strconv.FormatInt(at.UnixNano(), 10),
	}
	content := map[string]any{"dataPoints": []any{point}}
	switch n.form {
	case "histogram":
		point["count"], point["sum"] = strconv.Itoa(n.amount), float64(n.amount)
		point["bucketCounts"], point["explicitBounds"] = []string{"0", strconv.Itoa(n.amount)}, []float64{0.5}
		content["aggregationTemporality"] = 2
	case "sum":
		content["aggregationTemporality"], content["isMonotonic"] = 2, true
		fallthrough
	default:
		point["asInt"] = strconv.Itoa(n.amount)
	}
	return map[string]any{"name": "mycelvion." + unit[:3] + "." + n.name, "unit": n.unit, n.form: content}
}

// attributes returns attributes in the form of OTLP.
func attributes(given map[string]string) []any {
	list := make([]any, 0, len(given))
	for name, value := range given {
		list = append(list, map[string]any{"key": name, "value": map[string]string{"stringValue": value}})
	}
	return list
}
