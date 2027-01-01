// Data keys and rings of the stand-in for K18.

package trusttest

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// HaltWrapping halts the wrapping key of a purpose, as K14 does with the scope key: until Release it neither
// wraps nor opens anything, and all other keys go on.
func (v *Vault) HaltWrapping(purpose string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.halted = append(v.halted, purpose)
}

// RenewWrapping gives the halted wrapping key of a purpose a new version, as K18 does within seconds: new values
// work again, and only what was sealed before stays closed until Release.
func (v *Vault) RenewWrapping(purpose string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for index, each := range v.halted {
		if each == purpose {
			v.halted[index] = v.latest(purpose)
		}
	}
	v.versions[purpose]++
}

// latest returns the version of a wrapping key that new values get. The caller holds the lock.
func (v *Vault) latest(purpose string) string {
	return fmt.Sprintf("%s/main@%d", purpose, v.versions[purpose]+1)
}

// Release ends every halt of a wrapping key.
func (v *Vault) Release() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.halted = nil
}

// useWrapping does the same as use for a wrapping key of a purpose, which can be halted on its own. An attempt
// during the halt counts as well. The caller holds the lock.
func (v *Vault) useWrapping(operation, purpose, key string) (map[string]any, error) {
	note, err := v.use(operation, purpose)
	if err == nil && (slices.Contains(v.halted, purpose) || slices.Contains(v.halted, key)) {
		return nil, v.catalogue.New("halted.halt")
	}
	return note, err
}

// wrap encrypts a data key, normally a new one.
func (v *Vault) wrap(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Purpose string `json:"purpose"`
		Ring    string `json:"ring"`
		DataKey []byte `json:"data_key"`
		Context string `json:"context"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	name := v.latest(order.Purpose)
	note, err := v.useWrapping("wrap", order.Purpose, name)
	if err != nil {
		return nil, err
	}
	if order.Ring != "" {
		name = v.keyOf(order.Ring)
	} else if err := v.addWrapping(name); err != nil {
		return nil, err
	}
	key, known := v.wrapping[name]
	if !known {
		return nil, v.catalogue.New("invalid.not_found")
	}
	answer := map[string]any{"key": name, "journal": note}
	if order.DataKey == nil {
		order.DataKey = make([]byte, 32)
		if _, err := rand.Read(order.DataKey); err != nil {
			return nil, err
		}
		answer["plaintext"] = order.DataKey
	}
	//nolint:gosec // this cipher makes its own random nonce
	answer["wrapped"] = key.Seal(nil, nil, order.DataKey, []byte(order.Context))
	return server.JSON(http.StatusOK, answer), nil
}

// unwrap decrypts a data key.
func (v *Vault) unwrap(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Key     string `json:"key"`
		Wrapped []byte `json:"wrapped"`
		Context string `json:"context"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	purpose, name, _ := strings.Cut(order.Key, "/")
	holder, _, _ := strings.Cut(name, "@")
	if err := v.ofPerson(request, purpose, holder); err != nil {
		return nil, err
	}
	note, err := v.useWrapping("unwrap", purpose, order.Key)
	if err != nil {
		return nil, err
	}
	if err := v.gone(order.Key); err != nil {
		return nil, err
	}
	key, known := v.wrapping[order.Key]
	if !known {
		return nil, v.catalogue.New("invalid.not_found")
	}
	plaintext, err := key.Open(nil, nil, order.Wrapped, []byte(order.Context))
	if err != nil {
		return nil, v.catalogue.New("invalid.request", problem.WithCause(err))
	}
	return server.JSON(http.StatusOK, map[string]any{
		"plaintext": plaintext, "valid_until": wire.At(time.Now().Add(5 * time.Minute)), "journal": note,
	}), nil
}

// create makes a ring, or the key of a purpose that exists only on request.
func (v *Vault) create(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order struct {
		Purpose string `json:"purpose"`
		Ring    struct {
			Holder    wire.Pseudonym `json:"holder"`
			Year      int            `json:"year"`
			Retention string         `json:"retention"`
		} `json:"ring"`
	}
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	if err := v.ofPerson(request, order.Purpose, string(order.Ring.Holder)); err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, err := v.use("create", order.Purpose); err != nil {
		return nil, err
	}
	if order.Ring.Holder == "" {
		return v.createSigning(order.Purpose)
	}
	ring := keys.Ring{
		Purpose: order.Purpose, Holder: order.Ring.Holder, Year: order.Ring.Year, Retention: order.Ring.Retention,
	}.ID()
	name := v.keyOf(ring)
	if _, exists := v.wrapping[name]; exists {
		return nil, v.exists()
	}
	if err := v.addWrapping(name); err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, map[string]any{
		"ref": name, "purpose": order.Purpose, "algorithm": "A256GCM", "state": "active",
		"store": "test", "ring": ring, "created": wire.Now(),
	}), nil
}

// createSigning makes the keys of a purpose before their first use. The caller holds the lock.
func (v *Vault) createSigning(purpose string) (*server.Answer, error) {
	if _, exists := v.signing[purpose]; exists {
		return nil, v.exists()
	}
	made, err := v.signingFor(purpose)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusCreated, map[string]any{
		"ref": made.public[0].KeyID, "purpose": purpose, "algorithm": made.public[0].Algorithm,
		"state": "active", "store": "test", "created": wire.Now(),
	}), nil
}

// exists refuses to create something again. It uses the only conflict among the shared codes; K18
// has one of its own.
func (v *Vault) exists() error {
	return v.catalogue.New("conflict.idempotency")
}

// addWrapping makes a wrapping key unless it exists. The caller holds the lock.
func (v *Vault) addWrapping(name string) error {
	if _, exists := v.wrapping[name]; exists {
		return nil
	}
	secret := make([]byte, 32)
	_, errRandom := rand.Read(secret)
	block, errBlock := aes.NewCipher(secret)
	if err := errors.Join(errRandom, errBlock); err != nil {
		return err
	}
	key, err := cipher.NewGCMWithRandomNonce(block)
	v.wrapping[name] = key
	return err
}
