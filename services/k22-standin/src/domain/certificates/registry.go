// Package certificates holds the rules of the development stand-in of K22: which component gets,
// renews and revokes which certificate (K22 LLD 3, 4 and 7).
package certificates

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
)

// credentialLife is the longest time an enrolment credential is valid (Catenarch limit).
const credentialLife = 7 * 24 * time.Hour

// killSwitch is the only component that may revoke certificates.
const killSwitch = "k14"

// Refusal is a reason not to act, named as in Catenarch's error catalogue.
type Refusal string

// The refusals the stand-in knows.
const (
	RequestInvalid    Refusal = "REQUEST_INVALID"
	CredentialInvalid Refusal = "CREDENTIAL_INVALID" //nolint:gosec // the name of a refusal
	ProfileMismatch   Refusal = "PROFILE_MISMATCH"
	KeyReused         Refusal = "KEY_REUSED"
	NotAuthenticated  Refusal = "NOT_AUTHENTICATED"
	AuthorityScope    Refusal = "AUTHORITY_SCOPE"
	NotFound          Refusal = "NOT_FOUND"
)

// Error implements error.
func (r Refusal) Error() string { return string(r) }

// Store keeps the state of the registry. It is written before an answer leaves, so a restart
// forgets nothing that was given out.
type Store interface {
	Save(state []byte) error
}

// credential is an enrolment credential; only its digest is kept.
type credential struct {
	Component string    `json:"component"`
	Digest    string    `json:"digest"`
	Expires   time.Time `json:"expires"`
	// Request is the digest of the request that used the credential, Serial its certificate.
	Request string `json:"request,omitzero"`
	Serial  string `json:"serial,omitzero"`
}

// issue is a certificate that was given out.
type issue struct {
	Component   string          `json:"component"`
	Certificate identity.Issued `json:"certificate"`
	KeyDigest   string          `json:"key_digest"`
	Revoked     bool            `json:"revoked,omitzero"`
}

// records is everything the registry remembers. A credential has the name of the place it was put in.
type records struct {
	Authority   []byte                 `json:"authority"`
	Credentials map[string]*credential `json:"credentials"`
	Issued      map[string]*issue      `json:"issued"`
}

// Registry issues component certificates of one installation.
type Registry struct {
	installation string
	authority    *localca.Authority
	store        Store
	now          func() time.Time

	mu      sync.Mutex
	records records
}

// Open creates a registry from its saved state, or a new one when there is none. The address is the
// one at which components reach the stand-in.
func Open(state []byte, installation, address string, store Store) (*Registry, error) {
	opened := &Registry{installation: installation, store: store, now: time.Now}
	opened.records = records{Credentials: map[string]*credential{}, Issued: map[string]*issue{}}
	if len(state) == 0 {
		authority, err := localca.New(installation, address)
		if err != nil {
			return nil, err
		}
		opened.authority = authority
		return opened, opened.save()
	}
	if err := json.Unmarshal(state, &opened.records); err != nil {
		return nil, fmt.Errorf("read registry state: %w", err)
	}
	authority, err := localca.Load(opened.records.Authority, address)
	if err != nil {
		return nil, err
	}
	opened.authority = authority
	return opened, nil
}

// Authority returns the authority behind the registry.
func (r *Registry) Authority() *localca.Authority {
	return r.authority
}

// save writes the state; the caller holds the lock or is the only user.
func (r *Registry) save() error {
	authority, err := r.authority.Save()
	if err != nil {
		return err
	}
	r.records.Authority = authority
	state, err := json.Marshal(r.records)
	if err != nil {
		return fmt.Errorf("encode registry state: %w", err)
	}
	return r.store.Save(state)
}

// NeedsCredential reports whether a place has no credential with which a component could enrol.
func (r *Registry) NeedsCredential(place string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.records.Credentials[place]
	return known == nil || known.Request != "" || !r.now().Before(known.Expires)
}

// NewCredential creates a single-use credential for a component; an older one in the same place becomes
// invalid.
func (r *Registry) NewCredential(place, component string) (string, error) {
	if _, err := identity.NewName(r.installation, component); err != nil {
		return "", err
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails (crypto/rand)
	text := base64.RawURLEncoding.EncodeToString(secret)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records.Credentials[place] = &credential{
		Component: component, Digest: digest([]byte(text)), Expires: r.now().Add(credentialLife),
	}
	return text, r.save()
}

// Enrol exchanges a credential for the first certificate of the component it was made for. The same
// request again gives the same certificate.
func (r *Registry) Enrol(secret, request string) (identity.Issued, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.find(secret)
	if known == nil || !r.now().Before(known.Expires) {
		return identity.Issued{}, CredentialInvalid
	}
	if known.Request != "" {
		if known.Request != digest([]byte(request)) {
			return identity.Issued{}, CredentialInvalid
		}
		return r.records.Issued[known.Serial].Certificate, nil
	}
	issued, err := r.issue(known.Component, request)
	if err != nil {
		return identity.Issued{}, err
	}
	known.Request, known.Serial = digest([]byte(request)), issued.Serial
	return issued, r.save()
}

// find returns what is known about a credential, or nil.
func (r *Registry) find(secret string) *credential {
	wanted := digest([]byte(secret))
	for _, known := range r.records.Credentials {
		if known.Digest == wanted {
			return known
		}
	}
	return nil
}

// Renew issues the next certificate of a component. The serial is that of the certificate the
// component proved its name with.
func (r *Registry) Renew(peer identity.Name, serial, request string) (identity.Issued, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current := r.records.Issued[serial]
	if peer.Installation != r.installation || current == nil || current.Revoked {
		return identity.Issued{}, NotAuthenticated
	}
	issued, err := r.issue(peer.Component, request)
	if err != nil {
		return identity.Issued{}, err
	}
	return issued, r.save()
}

// issue signs a certificate for a request with a key that was never certified before.
func (r *Registry) issue(component, request string) (identity.Issued, error) {
	key, err := keyDigest(request)
	if err != nil {
		return identity.Issued{}, err
	}
	for serial, known := range r.records.Issued {
		if known.KeyDigest == key {
			return identity.Issued{}, KeyReused
		}
		if !r.now().Before(known.Certificate.NotAfter) && !r.isReferenced(serial) {
			delete(r.records.Issued, serial)
		}
	}
	name, err := identity.NewName(r.installation, component)
	if err != nil {
		return identity.Issued{}, err
	}
	issued, err := r.authority.Issue(name, request)
	if errors.Is(err, localca.ErrRequest) {
		return identity.Issued{}, fmt.Errorf("%w: %w", ProfileMismatch, err)
	}
	if err != nil {
		return identity.Issued{}, err
	}
	r.records.Issued[issued.Serial] = &issue{Component: component, Certificate: issued, KeyDigest: key}
	return issued, nil
}

// isReferenced reports whether a used credential still answers with the certificate.
func (r *Registry) isReferenced(serial string) bool {
	for _, known := range r.records.Credentials {
		if known.Serial == serial {
			return true
		}
	}
	return false
}

// Revoke puts a certificate on the revocation list. Only the kill switch may do that.
func (r *Registry) Revoke(caller identity.Name, issuer, serial string) (identity.Issued, error) {
	if caller.Installation != r.installation || caller.Component != killSwitch {
		return identity.Issued{}, AuthorityScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.records.Issued[serial]
	if issuer != localca.ID || known == nil {
		return identity.Issued{}, NotFound
	}
	if !known.Revoked {
		if err := r.authority.Revoke(serial); err != nil {
			return identity.Issued{}, err
		}
		known.Revoked = true
	}
	return known.Certificate, r.save()
}

// keyDigest returns the digest of the public key in a certificate request.
func keyDigest(request string) (string, error) {
	block, _ := pem.Decode([]byte(request))
	if block == nil {
		return "", RequestInvalid
	}
	parsed, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return "", RequestInvalid
	}
	return digest(parsed.RawSubjectPublicKeyInfo), nil
}

// digest returns the SHA-256 of a value in hexadecimal.
func digest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
