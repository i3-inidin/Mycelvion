// The certificate that a door shows. It comes from an authority that browsers trust, not from K22.

package door

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// lookPause is the time between two looks at the file.
	lookPause = time.Minute
	// warnBefore is how long before its end somebody has to know that a certificate ends.
	warnBefore = 14 * 24 * time.Hour
)

// certificate is the content of a file with a certificate, the ones above it, and its key, all in PEM
// form. Whoever gets certificates for the installation replaces the file; the door notices that.
type certificate struct {
	file    string
	log     *slog.Logger
	current atomic.Pointer[tls.Certificate]

	mu sync.Mutex
	// fault is why the file could not be used the last time.
	fault error
}

// load reads the file. It is used only when all its parts belong together.
func (c *certificate) load() error {
	content, err := fs.ReadFile(os.DirFS(filepath.Dir(c.file)), filepath.Base(c.file))
	if err != nil {
		return fmt.Errorf("read the certificate for the outside: %w", err)
	}
	found, err := tls.X509KeyPair(content, content)
	if err != nil {
		return fmt.Errorf("use the certificate for the outside: %w", err)
	}
	if before := c.current.Swap(&found); before != nil && !before.Leaf.Equal(found.Leaf) {
		c.log.Info("certificate for the outside replaced")
	}
	return nil
}

// watch reads the file every minute until the context ends.
func (c *certificate) watch(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(lookPause):
			c.refresh()
		}
	}
}

// refresh reads the file again. If it cannot be used, the door goes on with the certificate it has, and
// the health report says why.
func (c *certificate) refresh() {
	err := c.load()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil && c.fault == nil {
		c.log.Warn("certificate for the outside not refreshed", "error", err)
	}
	c.fault = err
}

// state returns what somebody has to do about the certificate, or nil.
func (c *certificate) state() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ends := c.current.Load().Leaf.NotAfter
	switch left := time.Until(ends); {
	case left <= 0:
		return errors.Join(fmt.Errorf("ended on %s", ends.Format(time.DateOnly)), c.fault)
	case left < warnBefore:
		return errors.Join(fmt.Errorf("ends on %s", ends.Format(time.DateOnly)), c.fault)
	}
	return c.fault
}
