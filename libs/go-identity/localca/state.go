// The authority as one file, for the development stand-in of K22 (K22 LLD 7).

package localca

import (
	"crypto/mldsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"time"
)

// state is the content of the file. It holds a private key and is only for development.
type state struct {
	Installation string               `json:"installation"`
	Key          string               `json:"key"`
	Certificate  string               `json:"certificate"`
	Revoked      map[string]time.Time `json:"revoked"`
}

// Save returns the state of the authority: key, certificate and revoked serials.
func (a *Authority) Save() ([]byte, error) {
	key, err := x509.MarshalPKCS8PrivateKey(a.key)
	if err != nil {
		return nil, fmt.Errorf("encode authority key: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return json.Marshal(state{
		Installation: a.installation,
		Key:          encode("PRIVATE KEY", key),
		Certificate:  encode("CERTIFICATE", a.root.Raw),
		Revoked:      maps.Clone(a.revoked),
	})
}

// Load returns the authority a file was saved from.
func Load(data []byte, address string) (*Authority, error) {
	var saved state
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("read authority state: %w", err)
	}
	keyBlock, _ := pem.Decode([]byte(saved.Key))
	certificateBlock, _ := pem.Decode([]byte(saved.Certificate))
	if keyBlock == nil || certificateBlock == nil {
		return nil, errors.New("authority state lacks key or certificate")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("read authority key: %w", err)
	}
	key, ok := parsed.(*mldsa.PrivateKey)
	if !ok {
		return nil, errors.New("authority key is not an ML-DSA key")
	}
	authority, err := open(saved.Installation, address, key, certificateBlock.Bytes)
	if err != nil {
		return nil, err
	}
	maps.Copy(authority.revoked, saved.Revoked)
	return authority, nil
}
