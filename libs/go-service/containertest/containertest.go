// Package containertest runs programs that are not ours in containers for tests: databases, the
// event transport, key stores. Docker must be on the machine; without it the tests fail.
package containertest

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// logLines is how much of a program's log a failed test shows.
const logLines = "40"

// Program is what runs in a container.
type Program struct {
	// Image is pinned by its digest.
	Image string
	// Port is the port of the program that the test reaches.
	Port int
	// Files are readable for the program in /input.
	Files map[string][]byte
	// Options are further options of docker run, Arguments go to the program.
	Options, Arguments []string
}

// Container is a program that runs.
type Container struct {
	// Address is the host:port on this machine at which the test reaches the program. It stays the
	// same when the program is stopped and started again.
	Address string

	id, directory string
}

// Run starts a program and does not wait until it answers.
func Run(program Program) (*Container, error) {
	directory, err := os.MkdirTemp("", "containertest-*")
	if err != nil {
		return nil, err
	}
	started := &Container{directory: directory}
	if err := started.start(program); err != nil {
		return nil, errors.Join(err, started.Remove())
	}
	return started, nil
}

// start writes the files and runs the image.
func (c *Container) start(program Program) error {
	// The program runs as a user of its own, so files and directory are open. They hold only what
	// this test has made for itself.
	if err := os.Chmod(c.directory, 0o755); err != nil { //nolint:gosec // see above
		return err
	}
	for name, content := range program.Files {
		path := filepath.Join(c.directory, name)
		if err := os.WriteFile(path, content, 0o644); err != nil { //nolint:gosec // see above
			return err
		}
	}
	var err error
	if c.Address, err = freeAddress(); err != nil {
		return err
	}
	arguments := []string{
		"run", "--detach", "--volume", c.directory + ":/input:ro",
		"--publish", c.Address + ":" + strconv.Itoa(program.Port),
	}
	arguments = append(append(arguments, program.Options...), program.Image)
	c.id, err = docker(append(arguments, program.Arguments...)...)
	return err
}

// freeAddress returns an address at which nothing listens. Its port is outside the range from which
// the system gives ports to connections.
func freeAddress() (string, error) {
	var last error
	for range 20 {
		address := fmt.Sprintf("127.0.0.1:%d", 20000+rand.IntN(10000)) //nolint:gosec // only a port
		listener, err := net.Listen("tcp", address)
		if err == nil {
			return address, listener.Close()
		}
		last = err
	}
	return "", last
}

// Log returns the end of what the program has written, to explain a failure.
func (c *Container) Log() string {
	show := exec.Command("docker", "logs", "--tail", logLines, c.id) //nolint:gosec // own container
	text, err := show.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("no log: %v", err)
	}
	return string(text)
}

// Stop ends the program and keeps what it has stored.
func (c *Container) Stop() error {
	_, err := docker("stop", "-t", "10", c.id)
	return err
}

// Continue starts a stopped program again.
func (c *Container) Continue() error {
	_, err := docker("start", c.id)
	return err
}

// Remove ends the program and deletes everything it has stored.
func (c *Container) Remove() error {
	var err error
	if c.id != "" {
		_, err = docker("rm", "--force", "--volumes", c.id)
	}
	return errors.Join(err, os.RemoveAll(c.directory))
}

// docker runs a command and returns the first line of its output.
func docker(arguments ...string) (string, error) {
	output, err := exec.Command("docker", arguments...).Output() //nolint:gosec // only from tests
	if err != nil {
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			return "", fmt.Errorf("docker %s: %w: %s", arguments[0], err, failed.Stderr)
		}
		return "", fmt.Errorf("docker %s: %w", arguments[0], err)
	}
	line, _, _ := strings.Cut(string(output), "\n")
	return strings.TrimSpace(line), nil
}
