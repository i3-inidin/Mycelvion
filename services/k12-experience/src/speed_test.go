//go:build !race

// Measures the numbers that K12 LLD 5 promises. The race detector makes everything several times slower,
// so a run with it, as in CI, leaves this file out.

package main

import (
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// K12 takes at least 200 runs a second. The time includes the work of the stand-ins.
func TestTheSpeedOfRecording(t *testing.T) {
	s := start(t)
	const senders, each, least = 16, 100, 200
	if _, _, code := s.records(s.client("k05", anna), "first", answered()); code != "" {
		t.Fatal(code)
	}
	var group sync.WaitGroup
	begin := time.Now()
	for range senders {
		calls := s.client("k05", anna)
		group.Go(func() {
			for range each {
				ctx, cancel := callctx.With(t.Context(), callctx.NewCall("learn"))
				call, _ := callctx.From(ctx)
				body := answered()
				body["run"] = call.Run
				input := client.Input{Header: keyed(string(call.Run)), Body: body}
				if _, err := calls.Call(ctx, "recordRun", input, nil); err != nil {
					t.Error(err)
				}
				cancel()
			}
		})
	}
	group.Wait()
	speed := senders * each / time.Since(begin).Seconds()
	t.Logf("%.0f runs a second", speed)
	if speed < least {
		t.Errorf("%.0f runs a second instead of %d", speed, least)
	}
}
