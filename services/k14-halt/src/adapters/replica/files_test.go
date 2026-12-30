package replica

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
)

// The log of the unit names things as all components do, and does not repeat what raft repeats.
func TestLogOfRaft(t *testing.T) {
	var text bytes.Buffer
	log := raftLog(slog.New(slog.NewTextHandler(&text, nil)))
	for range 2 {
		log.Error("failed to contact", "server-id", "2", "time", time.Second)
	}
	log.Info("updating configuration", "servers", hclog.Fmt("%d of %d", 2, 3))
	log.Debug("nothing for the unit")
	lines := strings.Split(strings.TrimSpace(text.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `level=WARN msg="raft: failed to contact" node=2 time=1s`) ||
		!strings.Contains(lines[1], `level=INFO msg="raft: updating configuration" servers="2 of 3"`) {
		t.Errorf("log %q", lines)
	}
}
