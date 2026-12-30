package postgres

import (
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

// spent is a key that was held for longer than K18 allows.
type spent struct{ dataKey }

// Seal implements dataKey.
func (spent) Seal([]byte, string) ([]byte, error) { return nil, keys.ErrExpired }

// Spend makes the key of a dialogue one that was held for too long.
func Spend(made conversations.Dialogue) {
	held := made.(*dialogue).lock
	held.key = spent{held.key}
}
