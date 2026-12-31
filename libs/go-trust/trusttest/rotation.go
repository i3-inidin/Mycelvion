// Emergency rotation in the stand-in for K18 (K18 LLD 4.7).

package trusttest

// Lock halts the keys with which a purpose signs now. K18 publishes them no more and refuses them for a reason:
// halted.halt as long as the halt lasts, forbidden.state afterwards. The purpose has no key until Renew.
func (v *Vault) Lock(purpose, reason string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	keys := v.signing[purpose]
	if keys == nil {
		return // nobody has used the purpose, so nobody knows a key of it
	}
	for _, key := range keys.public {
		v.locked[key.KeyID] = reason
	}
	keys.public = nil
}

// Renew gives a purpose the next version of its keys, which signs at once.
func (v *Vault) Renew(purpose string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.renewed[purpose]++
	delete(v.signing, purpose) // the next use makes them
}
