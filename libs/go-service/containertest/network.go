package containertest

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"strconv"
)

// Network is a second way to a program. It can break without a word: then nothing answers at its address
// any more, not even the machine, as if the program had lost its power. The first way stays.
type Network struct {
	// Address is the host:port at which this machine reaches the program on this way.
	Address string

	name string
	of   *Container
}

// Join gives a program a second way to one of its ports.
func (c *Container) Join(port int) (*Network, error) {
	made := &Network{name: fmt.Sprintf("containertest-%d", rand.Uint64()), of: c} //nolint:gosec // only a name
	if _, err := docker("network", "create", made.name); err != nil {
		return nil, err
	}
	_, err := docker("network", "connect", made.name, c.id)
	if err == nil {
		var host string
		host, err = docker("inspect", "--format",
			fmt.Sprintf("{{(index .NetworkSettings.Networks %q).IPAddress}}", made.name), c.id)
		made.Address = net.JoinHostPort(host, strconv.Itoa(port))
	}
	if err != nil {
		return nil, errors.Join(err, made.Remove())
	}
	return made, nil
}

// Break ends the way without a word to those who use it.
func (n *Network) Break() error {
	_, err := docker("network", "disconnect", "--force", n.name, n.of.id)
	return err
}

// Remove deletes what Join has made.
func (n *Network) Remove() error {
	// The way may have ended already.
	_ = n.Break()
	_, err := docker("network", "rm", n.name)
	return err
}
