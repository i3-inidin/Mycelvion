// Package journal writes what K01 does by itself into the evidence chain (K13 LLD 2).
package journal

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// application is what the web application is called at K02 and in the evidence chain.
const application = "s-k01"

// Sessions implements session.Journal.
type Sessions struct{ chain *evidence.Writer }

// NewSessions returns the journal of the sessions of the web application.
func NewSessions(chain *evidence.Writer) *Sessions {
	return &Sessions{chain: chain}
}

// Started implements session.Journal.
func (s *Sessions) Started(ctx context.Context, begun *session.Session) error {
	return s.write(ctx, begun, "started")
}

// write writes a change of a session. The same change of the same session is always the same entry.
func (s *Sessions) write(ctx context.Context, changed *session.Session, change string) error {
	_, err := s.chain.Write(ctx, evidence.Entry{
		Type: "k01.session", Key: string(changed.ID) + "/" + change,
		Fields: struct {
			Channel string `json:"channel"`
			Change  string `json:"change"`
			Client  string `json:"client"`
		}{"web", change, application},
	})
	return err
}
