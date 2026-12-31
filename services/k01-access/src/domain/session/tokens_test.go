package session

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Another instance can end a session, and this one does not hear about it.
func TestATokenDoesNotStayInMemory(t *testing.T) {
	kept, now := &tokens{held: map[wire.ID]*slot{}}, time.Now().Unix()
	for session, left := range map[wire.ID]int64{"used": 240, "forgotten": 60} {
		kept.of(session).token = &callctx.Token{IssuedAt: now + left - 300, Expires: now + left}
	}
	kept.tidy()
	if len(kept.held) != 1 || kept.held["used"] == nil {
		t.Errorf("%d tokens are left", len(kept.held))
	}
}
