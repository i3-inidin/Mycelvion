// Measures where the time of a decision goes. This file never gets into main: it fails always, so that CI
// shows what it has found.

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

const (
	profiling = "K03_PROFILE"
	lasting   = 12 * time.Second
)

// TestProfile runs itself again without the race detector, which costs more than everything it watches.
func TestProfile(t *testing.T) {
	if os.Getenv(profiling) == "" {
		again := exec.CommandContext(t.Context(), "go", "test", "-v", "-count=1", "-run", "^TestProfile$", "-timeout", "4m", ".")
		again.Env = append(os.Environ(), profiling+"=1")
		output, err := again.CombinedOutput()
		var lines []string
		for line := range strings.Lines(string(output)) {
			if !strings.HasPrefix(line, "{") {
				lines = append(lines, line)
			}
		}
		t.Errorf("the measurement (%v)\n%s", err, strings.Join(lines, ""))
		return
	}
	stage := start(t, trusttest.New(t), nil)
	ctx := under(t, answering)
	// K09 keeps its token for K03 in the middle of a search, and so K03 keeps the one for K13.
	text, key, err := stage.Issuer.Session(callctx.Token{Subject: anna}).Token(ctx, callctx.Call{Caller: "k09"}, "k03")
	if err != nil {
		t.Fatal(err)
	}
	asks := decision.NewClient(stage.Client("k09", decision.Provider(stage.address), given{text, key}),
		servicetest.Catalogue(t, "k09"))
	hits := make([]decision.Resource, 200)
	for index := range hits {
		hits[index] = document("doc-"+strconv.Itoa(index), "g-team")
	}
	one := func() error {
		_, err := asks.Decide(ctx, decision.Question{Action: "read", Resource: hits[0]})
		return err
	}
	many := func() error {
		_, err := asks.DecideAll(ctx, "read", hits)
		return err
	}
	fmt.Println("cores", runtime.NumCPU(), runtime.Version())
	for name, call := range map[string]func() error{"decide": one, "decideBatch": many} {
		for range 20 {
			if err := call(); err != nil {
				t.Fatal(err)
			}
		}
		for _, callers := range []int{1, 16} {
			measure(t, fmt.Sprintf("%s, %d callers", name, callers), callers, call)
		}
		old := debug.SetGCPercent(800)
		measure(t, name+", 16 callers, GOGC 800", 16, call)
		debug.SetGCPercent(old)
		profiled(t, name, call)
	}
}

// given is a token that somebody has already.
type given struct {
	text string
	key  *jose.LocalSigner
}

// Token implements client.Tokens.
func (g given) Token(context.Context, callctx.Call, string) (string, *jose.LocalSigner, error) {
	return g.text, g.key, nil
}

// used returns the processor time of this process.
func used() time.Duration {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		panic(err)
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}

// measure lets some callers ask for a time and prints what a call costs.
func measure(t *testing.T, name string, callers int, call func() error) {
	t.Helper()
	var calls, failed atomic.Int64
	var all sync.WaitGroup
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	began, cpu := time.Now(), used()
	for range callers {
		all.Go(func() {
			for time.Since(began) < lasting {
				if err := call(); err != nil {
					if failed.Add(1) == 1 {
						fmt.Println("failed:", err)
					}
					continue
				}
				calls.Add(1)
			}
		})
	}
	all.Wait()
	took, cpu := time.Since(began), used()-cpu
	runtime.ReadMemStats(&after)
	count := max(calls.Load(), 1)
	fmt.Printf("== %s: %d calls, %d failed, %.0f/s, %.2f ms of a caller, %.2f ms of a core each, %d KB and %d objects each, %d collections\n",
		name, count, failed.Load(), float64(count)/took.Seconds(),
		took.Seconds()*1000*float64(callers)/float64(count), cpu.Seconds()*1000/float64(count),
		int64(after.TotalAlloc-before.TotalAlloc)/count/1024, int64(after.Mallocs-before.Mallocs)/count,
		after.NumGC-before.NumGC)
}

// profiled prints the profile of the processor and of the memory.
func profiled(t *testing.T, name string, call func() error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cpu")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := pprof.StartCPUProfile(file); err != nil {
		t.Fatal(err)
	}
	measure(t, name+", 8 callers, profiled", 8, call)
	pprof.StopCPUProfile()
	_ = file.Close()
	show(t, name+": itself", "-top", "-nodecount=45", path)
	show(t, name+": with what it calls", "-top", "-cum", "-nodecount=170", path)
	show(t, name+": below the decision", "-top", "-cum", "-nodecount=70", "-focus=k03-decision/src/(api|domain|adapters)", path)
	show(t, name+": what the server does before", "-top", "-cum", "-nodecount=60", "-focus=server..*Server..(admit|read|answer)$", "-ignore=evidencetest|trusttest", path)
	show(t, name+": the check of tokens", "-peek", `callctx\.\(\*Verifier\)\.Verify$|mldsa.*(Verify|Sign)$`, path)
}

// show prints one view of a profile.
func show(t *testing.T, title string, arguments ...string) {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), "go", append([]string{"tool", "pprof"}, arguments...)...).CombinedOutput()
	fmt.Printf("-- %s (%v)\n%s\n", title, err, output)
}
