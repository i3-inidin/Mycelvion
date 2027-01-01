// Whether the server works with the rights that Configuration has written.

package transport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	// Rights is the name of the item that CheckRights returns.
	Rights = "rights on the event transport"
	// answerTime is how long the server may take to answer CheckRights.
	answerTime = 5 * time.Second
)

// mark returns the subject to which only the administrator may publish, and only on a server that has the
// configuration for these users. Nobody may listen to it, and no stream keeps it. It stands for everything that
// Configuration writes, except where the server finds its files: that is no matter of the release.
func mark(server Server, users []user) (string, error) {
	administrator, err := administratorOf(server)
	if err != nil {
		return "", err
	}
	all := append([]user{administrator}, users...)
	slices.SortFunc(all, func(a, b user) int { return strings.Compare(a.User, b.User) })
	text, err := json.Marshal(map[string]any{"settings": settings(Server{}), "users": all}, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("the rights of the units: %w", err)
	}
	sum := sha256.Sum256(text)
	return server.Administrator + ".rights." + hex.EncodeToString(sum[:]), nil
}

// CheckRights says whether the server has read the configuration for these units: a server takes a new one
// only when somebody tells it to. What was changed by hand in the file does not show here, but in Compare. The
// connection is a new one of the administrator, which nobody uses for anything else, because the refusal stays
// its last error. With an error the item is Unknown: the server has not said anything that counts.
func CheckRights(ctx context.Context, connection *nats.Conn, server Server, units []Unit) (Item, error) {
	item := Item{Name: Rights, State: Unknown}
	users, err := grants(server.Installation, units)
	if err != nil {
		return item, err
	}
	subject, err := mark(server, users)
	if err != nil {
		return item, err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	// The server says nothing about a message that it accepts. A refusal comes before the answer to Flush.
	if err := errors.Join(connection.Publish(subject, nil), connection.FlushWithContext(ctx)); err != nil {
		return item, fmt.Errorf("ask the server for its rights: %w", err)
	}
	err = connection.LastError()
	switch {
	case err == nil:
		item.State = Right
		return item, nil
	case errors.Is(err, nats.ErrPermissionViolation):
		item.State = Different
		item.Differences = []string{"the server does not work with the configuration of this release"}
		return item, nil
	}
	return item, fmt.Errorf("ask the server for its rights: %w", err)
}
