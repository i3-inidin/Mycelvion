// What Docker says about the containers of the stand: whether each of them runs, and how often one has ended
// by itself and was started again.

package containers

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
)

const (
	// again makes Docker start a container whenever it ends by itself. Only a program whose description asks
	// for it has that.
	again = "always"
	// ended is the condition of whoever waits for a container that does something and ends.
	ended = "service_completed_successfully"
	// running is the state of a container whose program runs.
	running = "running"
	// told makes a line of what Docker knows about a container: the fields of a state.
	told = `{{index .Config.Labels "com.docker.compose.service"}} ` +
		`{{.State.Status}} {{.State.ExitCode}} {{.RestartCount}}`
)

// state is what Docker knows about a container.
type state struct {
	name, status string
	// code is the exit code of its last end, restarts how often Docker has started it again since the stand
	// has started it.
	code, restarts int
}

// states returns the states of all containers.
func (s *Stand) states(ctx context.Context) ([]state, error) {
	found, err := ask(ctx, "compose", "--file", s.path("compose.json"), "ps", "--all", "--quiet")
	if err != nil {
		return nil, err
	}
	lines, err := ask(ctx, append([]string{"inspect", "--format", told}, strings.Fields(found)...)...)
	if err != nil {
		return nil, err
	}
	return readStates(lines)
}

// ask returns what a command of Docker says.
func ask(ctx context.Context, arguments ...string) (string, error) {
	said, err := exec.CommandContext(ctx, "docker", arguments...).Output() //nolint:gosec // only our own arguments
	if err != nil {
		if failed, known := errors.AsType[*exec.ExitError](err); known {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(failed.Stderr)))
		}
		return "", fmt.Errorf("docker %s: %w", arguments[0], err)
	}
	return string(said), nil
}

// readStates reads one state from every line.
func readStates(lines string) ([]state, error) {
	var states []state
	for line := range strings.Lines(lines) {
		var read state
		if _, err := fmt.Sscan(line, &read.name, &read.status, &read.code, &read.restarts); err != nil {
			return nil, fmt.Errorf("the state of a container is %q: %w", strings.TrimSpace(line), err)
		}
		states = append(states, read)
	}
	return states, nil
}

// Whole waits until every unit is ready and then checks that every container runs. The error names those of
// which that is not true.
func (s *Stand) Whole(ctx context.Context) error {
	ready := s.Ready(ctx)
	text, err := os.ReadFile(s.path("compose.json"))
	if err != nil {
		return errors.Join(ready, err)
	}
	var content file
	if err := json.Unmarshal(text, &content); err != nil {
		return errors.Join(ready, err)
	}
	states, err := s.states(ctx)
	if err != nil {
		return errors.Join(ready, err)
	}
	return errors.Join(ready, down(content, states))
}

// down names every container that does not run although it should. Those that do something and end do not
// have to.
func down(content file, states []state) error {
	known, ends := map[string]state{}, map[string]bool{}
	for _, each := range states {
		known[each.name] = each
	}
	for name, each := range content.Services {
		if len(each.Profiles) > 0 {
			ends[name] = true
		}
		for other, after := range each.After {
			if after.Condition == ended {
				ends[other] = true
			}
		}
	}
	var faults []error
	for _, name := range slices.Sorted(maps.Keys(content.Services)) {
		found, exists := known[name]
		switch {
		case ends[name] || found.status == running:
		case !exists:
			faults = append(faults, fmt.Errorf("%s: there is no container", name))
		default:
			faults = append(faults,
				fmt.Errorf("%s: its container is %s, with exit code %d", name, found.status, found.code))
		}
	}
	return errors.Join(faults...)
}

// Running returns how many containers of the stand run.
func (s *Stand) Running(ctx context.Context) (int, error) {
	states, err := s.states(ctx)
	count := 0
	for _, each := range states {
		if each.status == running {
			count++
		}
	}
	return count, err
}

// Restarts says how often containers have ended by themselves and were started again. It counts from the
// moment in which the stand has started a container, also after Kill and Revive.
func (s *Stand) Restarts(ctx context.Context) (map[string]int, error) {
	states, err := s.states(ctx)
	if err != nil {
		return nil, err
	}
	counted := map[string]int{}
	for _, each := range states {
		if each.restarts > 0 {
			counted[each.name] = each.restarts
		}
	}
	return counted, nil
}

// reportRestarts prints which containers were started again, so that no end of a program stays unseen.
func (s *Stand) reportRestarts(ctx context.Context) error {
	counted, err := s.Restarts(ctx)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(counted)) {
		fmt.Printf("%s has ended by itself and was started again, %d times since the stand has started it\n",
			name, counted[name])
	}
	return nil
}
