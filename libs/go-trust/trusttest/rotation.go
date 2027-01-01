// Emergency rotation in the stand-in for K18 (K18 LLD 4.7).

package trusttest

import (
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Lock halts the keys with which a purpose signs now. K18 publishes them no more and refuses them for a reason:
// halted.halt as long as the halt lasts, forbidden.state afterwards. The purpose has no key until Renew.
func (v *Vault) Lock(purpose, reason string) { v.LockOnly(purpose, "", reason) }

// LockOnly does the same with one key of a pair, classical or post-quantum. The other one still signs, as long as
// nobody asks for both.
func (v *Vault) LockOnly(purpose, name, reason string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	keys := v.signing[purpose]
	if keys == nil {
		return // nobody has used the purpose, so nobody knows a key of it
	}
	keys.public = slices.DeleteFunc(keys.public, func(key jose.PublicKey) bool {
		if !strings.HasPrefix(key.KeyID, purpose+"/"+name) {
			return false
		}
		v.locked[key.KeyID], v.past[purpose] = reason, append(v.past[purpose], lockedKey{key, wire.Now()})
		return true
	})
}

// Renew gives a purpose the next version of its keys, which signs at once.
func (v *Vault) Renew(purpose string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.renewed[purpose]++
	delete(v.signing, purpose) // the next use makes them
}
