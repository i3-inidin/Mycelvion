//go:build !race

// Measures the numbers that K12 LLD 5 promises. The race detector makes everything several times slower,
// so a run with it, as in CI, leaves this file out.

package main

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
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

// 95 of 100 recalls take at most 100 ms, also from a store with the most entries it can hold.
func TestTheSpeedOfRecall(t *testing.T) {
	s := start(t)
	const asked, most = 400, 100 * time.Millisecond
	portal, assistant := s.client("k01", anna), s.client("k05", anna)
	for number := range entries.Most {
		if _, code := s.adds(portal, strconv.Itoa(number), always("More of this")); code != "" {
			t.Fatal(code)
		}
	}
	times := make([]time.Duration, 0, asked)
	for range asked {
		begin := time.Now()
		if got := s.recalls(assistant, "", "user_general"); !strings.HasPrefix(got, "complete, More") {
			t.Fatal(got)
		}
		times = append(times, time.Since(begin))
	}
	slices.Sort(times)
	median, slow := times[asked/2], times[asked*95/100]
	t.Logf("half of the recalls take %s, 95 of 100 take %s", median, slow)
	if slow > most {
		t.Errorf("95 of 100 recalls take %s instead of %s", slow, most)
	}
}
