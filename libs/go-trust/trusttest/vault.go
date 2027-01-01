// Stand-in for K18: keys in memory that sign and wrap for the purposes a test uses. Which component
// may use which purpose is not checked here; that is the task of the real key service.

package trusttest

import (
	"cmp"
	"context"
	"crypto"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed generated/k18.errors.v1.json
var errorsOfK18 []byte

// The purposes with a classical signature (K18 LLD 3); all others sign with ML-DSA only.
var (
	withEd25519 = []string{
		"k03.policy", "k04.package", "k11.rule-document", "k13.checkpoint", "k14.release", "k17.proof", "k18.journal",
	}
	withECDSA = []string{"k11.receipt"}
	// onlyECDSA are signatures that a system outside the platform verifies. Their keys exist only after
	// their component has asked for them.
	onlyECDSA = []string{"k02.external-token"}
)

// Vault is a key service in memory.
type Vault struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue
	mu        sync.Mutex
	signing   map[string]*signingKeys
	wrapping  map[string]cipher.AEAD
	// locked says for a version of a key why it signs no more, and renewed how many versions of a purpose came
	// after the first one.
	locked  map[string]string
	renewed map[string]int
	// past are the locked keys of a purpose, and records the signatures that were made.
	past      map[string][]lockedKey
	records   []record
	destroyed map[destruction]map[string]any
	// ended has the last certificate of every key that is destroyed, alone or with its ring.
	ended map[string]map[string]any
	// held are the rings that a legal hold keeps. late says that the key store does not answer, and unrecorded that
	// K13 does not.
	held       map[string]bool
	late       bool
	unrecorded bool
	// now is the clock of the certificates.
	now     func() time.Time
	journal []string
	failure string
	// halted are the purposes whose wrapping key is halted, and single versions of such a key.
	halted []string
	// versions is how often a wrapping key has got a new version, by its purpose.
	versions map[string]int
}

// signingKeys are the keys of one purpose. One of the classical keys is set for dual purposes.
type signingKeys struct {
	postQuantum *mldsa.PrivateKey
	edwards     ed25519.PrivateKey
	ecdsa       *ecdsa.PrivateKey
	public      []jose.PublicKey
}

// signOrder is the body of a request for signatures.
type signOrder struct {
	Purpose       string         `json:"purpose"`
	Key           string         `json:"key"`
	Algorithm     jose.Algorithm `json:"algorithm"`
	Hash          wire.Hash      `json:"hash"`
	Message       string         `json:"message"`
	Mu            string         `json:"mu"`
	Additional    jose.Algorithm `json:"additional"`
	AdditionalKey string         `json:"additional_key"`
}

// startVault starts the stand-in. A purpose gets its keys with its first use, unless they exist only on
// request.
func startVault(kernel *Kernel) *Vault {
	kernel.t.Helper()
	vault := &Vault{
		catalogue: problem.MustLoad("k18", errorsOfK18),
		signing:   map[string]*signingKeys{}, wrapping: map[string]cipher.AEAD{}, versions: map[string]int{},
		locked: map[string]string{}, renewed: map[string]int{}, past: map[string][]lockedKey{},
		destroyed: map[destruction]map[string]any{}, ended: map[string]map[string]any{}, held: map[string]bool{},
		now: time.Now,
	}
	vault.Address = kernel.serve("k18", keys.Contract, server.Handlers{
		"jwksForPurpose": vault.jwks, "sign": vault.sign, "wrap": vault.wrap, "unwrap": vault.unwrap,
		"createKey": vault.create, "destroy": vault.destroy, "health": vault.health,
		"getLockedKeys": vault.lockedKeys, "confirmSignatures": vault.confirm,
	})
	return vault
}

// Fail lets every use of a key fail with a reason such as halted.provider, and the key service says
// that it is halted; an empty reason ends that.
func (v *Vault) Fail(reason string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.failure = reason
}

// health says whether keys can be used.
func (v *Vault) health(context.Context, *server.Request) (*server.Answer, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	state := "ready"
	if v.failure != "" {
		state = "halted"
	}
	return server.JSON(http.StatusOK, map[string]any{"state": state, "adapters": []any{}}), nil
}

// Used returns how often an operation such as "sign k19.action-token" took place.
func (v *Vault) Used(operation string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(v.journal), func(entry string) bool { return entry != operation }))
}

// use notes the use of a purpose and returns the reference to that note. The caller holds the lock.
func (v *Vault) use(operation, purpose string) (map[string]any, error) {
	if v.failure != "" {
		return nil, v.catalogue.New(v.failure)
	}
	v.journal = append(v.journal, operation+" "+purpose)
	place := len(v.journal)
	return map[string]any{"instance": "test", "sequence": place, "hash": some(place)}, nil
}

// usable returns the keys of a purpose for a caller that wants to use them. The caller of this function
// holds the lock.
func (v *Vault) usable(purpose string) (*signingKeys, error) {
	if v.signing[purpose] == nil && slices.Contains(onlyECDSA, purpose) {
		return nil, v.catalogue.New("invalid.not_found")
	}
	return v.signingFor(purpose)
}

// signingFor returns the keys of a purpose and makes them when they are missing. The caller holds
// the lock.
func (v *Vault) signingFor(purpose string) (*signingKeys, error) {
	if found, known := v.signing[purpose]; known {
		return found, nil
	}
	made, public := &signingKeys{}, map[string]crypto.PublicKey{}
	var err error
	external := slices.Contains(onlyECDSA, purpose)
	if !external {
		if made.postQuantum, err = mldsa.GenerateKey(mldsa.MLDSA65()); err != nil {
			return nil, err
		}
		public["/post-quantum"] = made.postQuantum.PublicKey()
	}
	if slices.Contains(withEd25519, purpose) {
		if public["/classical"], made.edwards, err = ed25519.GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if external || slices.Contains(withECDSA, purpose) {
		if made.ecdsa, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			return nil, err
		}
		public["/classical"] = made.ecdsa.Public()
	}
	for name, key := range public {
		described, err := jose.NewPublicKey(fmt.Sprintf("%s%s@%d", purpose, name, v.renewed[purpose]+1), key)
		if err != nil {
			return nil, err
		}
		made.public = append(made.public, described)
	}
	v.signing[purpose] = made
	return made, nil
}

// public returns the verification keys of a purpose that has been used, otherwise none.
func (v *Vault) public(purpose string) []jose.PublicKey {
	v.mu.Lock()
	defer v.mu.Unlock()
	if found, known := v.signing[purpose]; known {
		return slices.Clone(found.public)
	}
	return nil
}

// jwks publishes the verification keys of a purpose.
func (v *Vault) jwks(_ context.Context, request *server.Request) (*server.Answer, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.failure != "" {
		return nil, v.catalogue.New(v.failure)
	}
	found, err := v.usable(request.Path["purpose"])
	if err != nil {
		return nil, err
	}
	return keySet(found.public...)
}

// sign makes one signature or two.
func (v *Vault) sign(_ context.Context, request *server.Request) (*server.Answer, error) {
	var order signOrder
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	note, err := v.use("sign", order.Purpose)
	if err != nil {
		return nil, err
	}
	if reason := cmp.Or(v.locked[order.Key], v.locked[order.AdditionalKey]); reason != "" {
		return nil, v.catalogue.New(reason)
	}
	private, err := v.usable(order.Purpose)
	if err != nil {
		return nil, err
	}
	answer, err := private.sign(order.Key, order.Algorithm, order)
	if err != nil {
		return nil, v.catalogue.New("invalid.request", problem.WithDetail(err.Error()))
	}
	made := []map[string]any{answer}
	if order.Additional != "" {
		other, err := private.sign(order.AdditionalKey, order.Additional, order)
		if err != nil {
			return nil, v.catalogue.New("invalid.request", problem.WithDetail(err.Error()))
		}
		answer["additional"], made = other, append(made, other)
	}
	if err := v.remember(order, note, made...); err != nil {
		return nil, err
	}
	answer["journal"] = note
	return server.JSON(http.StatusOK, answer), nil
}

// sign makes a signature with one of the keys.
func (k *signingKeys) sign(key string, algorithm jose.Algorithm, order signOrder) (map[string]any, error) {
	index := slices.IndexFunc(k.public, func(each jose.PublicKey) bool { return each.Algorithm == algorithm })
	if index < 0 || (key != "" && key != k.public[index].KeyID) {
		return nil, fmt.Errorf("no key %q for %s", key, algorithm)
	}
	var signature []byte
	var err error
	switch algorithm {
	case jose.MLDSA65:
		var mu []byte
		if mu, err = base64.RawURLEncoding.DecodeString(order.Mu); err == nil {
			signature, err = k.postQuantum.Sign(nil, mu, crypto.MLDSAMu)
		}
	case jose.EdDSA:
		var message []byte
		if message, err = base64.RawURLEncoding.DecodeString(order.Message); err == nil {
			signature = ed25519.Sign(k.edwards, message)
		}
	default:
		signature, err = signECDSA(k.ecdsa, order.Hash)
	}
	return map[string]any{
		"key": k.public[index].KeyID, "algorithm": algorithm,
		"signature": base64.RawURLEncoding.EncodeToString(signature),
	}, err
}

// signECDSA returns a signature in the form of JWS: r and s with 32 bytes each.
func signECDSA(key *ecdsa.PrivateKey, hash wire.Hash) ([]byte, error) {
	digest, err := hash.Bytes()
	if err != nil {
		return nil, err
	}
	r, s, err := ecdsa.Sign(rand.Reader, key, digest)
	if err != nil {
		return nil, err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return signature, nil
}
