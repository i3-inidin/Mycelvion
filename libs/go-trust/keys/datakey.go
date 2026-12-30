// Data keys: AES-256-GCM in the component, with a key that K18 wraps and unwraps (guideline 7.5).

package keys

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	dataKeySize = 32
	// holdFor is how long a component may keep the plaintext of a data key (K18 LLD 4.1).
	holdFor = 5 * time.Minute
)

var (
	// ErrExpired is returned for a data key that was held for too long; it must be unwrapped again.
	ErrExpired = errors.New("the data key was held for five minutes")
	// ErrSealed is returned when sealed data was changed, or belongs to another place or key.
	ErrSealed = errors.New("sealed data cannot be opened")
)

// DataKey encrypts the data of one object group. Key and Wrapped are stored with the data.
type DataKey struct {
	Key     wire.KeyRef
	Wrapped []byte

	aead  cipher.AEAD
	root  []byte
	until time.Time
}

// NewDataKey creates a data key under the key of a purpose, or of a ring for personal purposes. The
// binding, e.g. the name of the table, must be given again to unwrap the key.
func (s *Service) NewDataKey(ctx context.Context, purpose, ring, binding string) (*DataKey, error) {
	body := struct {
		Purpose string `json:"purpose"`
		Ring    string `json:"ring,omitzero"`
		Context string `json:"context,omitzero"`
	}{purpose, ring, binding}
	ctx, cancel := account(ctx, purpose)
	defer cancel()
	var answer struct {
		Key       wire.KeyRef `json:"key"`
		Wrapped   []byte      `json:"wrapped"`
		Plaintext []byte      `json:"plaintext"`
	}
	if _, err := s.calls.Call(ctx, "wrap", client.Input{Body: body}, &answer); err != nil {
		return nil, err
	}
	return s.dataKey(answer.Key, answer.Wrapped, answer.Plaintext, time.Now().Add(holdFor))
}

// OpenDataKey unwraps a stored data key.
func (s *Service) OpenDataKey(
	ctx context.Context, key wire.KeyRef, wrapped []byte, binding string,
) (*DataKey, error) {
	body := struct {
		Key     wire.KeyRef `json:"key"`
		Wrapped []byte      `json:"wrapped"`
		Context string      `json:"context,omitzero"`
	}{key, wrapped, binding}
	purpose, _, _ := strings.Cut(string(key), "/")
	ctx, cancel := account(ctx, purpose)
	defer cancel()
	var answer struct {
		Plaintext []byte         `json:"plaintext"`
		Until     wire.Timestamp `json:"valid_until"`
	}
	if _, err := s.calls.Call(ctx, "unwrap", client.Input{Body: body}, &answer); err != nil {
		return nil, err
	}
	return s.dataKey(key, wrapped, answer.Plaintext, answer.Until.Time)
}

// dataKey prepares the cipher and forgets the plaintext of the key.
func (s *Service) dataKey(key wire.KeyRef, wrapped, plaintext []byte, until time.Time) (*DataKey, error) {
	defer clear(plaintext)
	if len(plaintext) != dataKeySize {
		return nil, s.unusable(fmt.Errorf("data key of %d bytes under %s", len(plaintext), key))
	}
	block, err := aes.NewCipher(plaintext)
	if err != nil {
		return nil, s.defect(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, s.defect(err)
	}
	root, err := hkdf.Extract(sha256.New, plaintext, []byte("index"))
	if err != nil {
		return nil, s.defect(err)
	}
	return &DataKey{Key: key, Wrapped: wrapped, aead: aead, root: root, until: until}, nil
}

// Seal encrypts data. The place, e.g. table, row and field, is not secret but must be the same when
// the data is opened, so that nobody can move sealed data to another place.
func (k *DataKey) Seal(data []byte, place string) ([]byte, error) {
	if !time.Now().Before(k.until) {
		return nil, ErrExpired
	}
	return k.aead.Seal(nil, nil, data, []byte(place)), nil //nolint:gosec // this cipher makes its own random nonce
}

// Open decrypts what Seal returned for the same place.
func (k *DataKey) Open(sealed []byte, place string) ([]byte, error) {
	if !time.Now().Before(k.until) {
		return nil, ErrExpired
	}
	data, err := k.aead.Open(nil, nil, sealed, []byte(place))
	if err != nil {
		return nil, ErrSealed
	}
	return data, nil
}

// Index returns a value by which something can be found that is stored only in sealed form: the same
// text at the same place gives the same index, and without the key an index says nothing about its
// text. An index needs a data key of its own, one for everything that is searched together.
func (k *DataKey) Index(text, place string) ([]byte, error) {
	if !time.Now().Before(k.until) {
		return nil, ErrExpired
	}
	return hkdf.Expand(sha256.New, k.root, place+"\x00"+text, sha256.Size)
}

// Ring names keys that are destroyed together, normally those of one person (K18 LLD 4.5 and 4.8).
type Ring struct {
	Purpose string
	Holder  wire.Pseudonym
	// Year and Retention are only for k13.person, which has a ring per person, year and retention
	// class (K13 LLD 2.3).
	Year      int
	Retention string
}

// ID returns the identifier of the ring.
func (r Ring) ID() string {
	name := r.Purpose + "/" + string(r.Holder)
	if r.Year != 0 {
		name += "/" + strconv.Itoa(r.Year) + "/" + r.Retention
	}
	return name
}

// CreateRing creates a ring. One that exists already is no error, so that two first writes at the
// same time are safe.
func (s *Service) CreateRing(ctx context.Context, ring Ring) error {
	type holder struct {
		Holder    wire.Pseudonym `json:"holder"`
		Year      int            `json:"year,omitzero"`
		Retention string         `json:"retention,omitzero"`
	}
	return s.create(ctx, ring.Purpose, struct {
		Purpose string `json:"purpose"`
		Ring    holder `json:"ring"`
	}{ring.Purpose, holder{ring.Holder, ring.Year, ring.Retention}})
}

// CreateKey creates the key of a purpose that exists only on request of its component, such as
// k02.external-token (K18 LLD 3). One that exists already is no error.
func (s *Service) CreateKey(ctx context.Context, purpose string) error {
	return s.create(ctx, purpose, struct {
		Purpose string `json:"purpose"`
	}{purpose})
}

// create asks K18 for a key or ring.
func (s *Service) create(ctx context.Context, purpose string, body any) error {
	ctx, cancel := account(ctx, purpose)
	defer cancel()
	_, err := s.calls.Call(ctx, "createKey", client.Input{Body: body}, nil)
	if received, answered := client.Received(err); answered && received.Class == problem.Conflict {
		return nil
	}
	return err
}
