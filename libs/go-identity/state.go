// Certificate and key of a component over a restart of its process (K22 LLD 3). The file belongs on
// a memory file system that only this unit can read; it never leaves the machine.

package identity

import (
	"crypto/mldsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Block types of the state file.
const (
	certificateBlock = "CERTIFICATE"
	keyBlock         = "PRIVATE KEY"
)

// keep writes certificate, chain and key to the state file, if there is one. The file is replaced
// as a whole, so a crash leaves either the old or the new state.
func (i *Identity) keep(certificate *tls.Certificate) error {
	if i.state == "" {
		return nil
	}
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		return fmt.Errorf("encode certificate key: %w", err)
	}
	content := pem.EncodeToMemory(&pem.Block{Type: keyBlock, Bytes: key})
	for _, der := range certificate.Certificate {
		content = append(content, pem.EncodeToMemory(&pem.Block{Type: certificateBlock, Bytes: der})...)
	}
	draft, err := os.CreateTemp(filepath.Dir(i.state), ".identity-*")
	if err != nil {
		return fmt.Errorf("keep certificate: %w", err)
	}
	_, err = draft.Write(content)
	if err := errors.Join(err, draft.Close()); err != nil {
		return fmt.Errorf("keep certificate: %w", err)
	}
	if err := os.Rename(draft.Name(), i.state); err != nil {
		return fmt.Errorf("keep certificate: %w", err)
	}
	return nil
}

// restore uses the kept certificate. It returns why that is not possible, or nil.
func (i *Identity) restore() error {
	if i.state == "" {
		return errors.New("no certificate is kept over a restart")
	}
	content, err := os.ReadFile(i.state)
	if err != nil {
		return fmt.Errorf("kept certificate: %w", err)
	}
	certificate, err := parseState(content)
	if err != nil {
		return fmt.Errorf("kept certificate: %w", err)
	}
	leaf := certificate.Leaf
	if !time.Now().Before(leaf.NotAfter) {
		return fmt.Errorf("kept certificate ended at %s", leaf.NotAfter.Format(time.RFC3339))
	}
	others := make([]*x509.Certificate, 0, len(certificate.Certificate)-1)
	for _, der := range certificate.Certificate[1:] {
		other, err := x509.ParseCertificate(der)
		if err != nil {
			return fmt.Errorf("kept certificate: %w", err)
		}
		others = append(others, other)
	}
	if err := i.trust.checkChain(leaf, others, x509.ExtKeyUsageClientAuth); err != nil {
		return fmt.Errorf("kept certificate: %w", err)
	}
	if name, err := NameOf(leaf); err != nil || name != i.name {
		return errors.New("kept certificate is for another name")
	}
	i.current.Store(certificate)
	return nil
}

// parseState reads key and certificates and checks that they belong together.
func parseState(content []byte) (*tls.Certificate, error) {
	result := &tls.Certificate{}
	for {
		block, rest := pem.Decode(content)
		if block == nil {
			break
		}
		content = rest
		if block.Type == certificateBlock {
			result.Certificate = append(result.Certificate, block.Bytes)
			continue
		}
		key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, errors.New("key cannot be read")
		}
		result.PrivateKey = key
	}
	key, isMLDSA := result.PrivateKey.(*mldsa.PrivateKey)
	if !isMLDSA || len(result.Certificate) == 0 {
		return nil, errors.New("key or certificate is missing")
	}
	leaf, err := x509.ParseCertificate(result.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("read certificate: %w", err)
	}
	public, isMLDSA := leaf.PublicKey.(*mldsa.PublicKey)
	if !isMLDSA || !public.Equal(key.PublicKey()) {
		return nil, errors.New("key does not belong to the certificate")
	}
	result.Leaf = leaf
	return result, nil
}
