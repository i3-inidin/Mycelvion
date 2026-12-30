// ML-DSA-65 over an external μ, in both directions between Go and Rust.

package main

import (
	"crypto"
	"crypto/mldsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// sign signs the file message with the key in signing.key over its μ and writes signature.
func sign(directory *os.Root) error {
	text, err := directory.ReadFile("signing.key")
	if err != nil {
		return fmt.Errorf("read key: %w", err)
	}
	block, _ := pem.Decode(text)
	if block == nil {
		return errors.New("signing key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse key: %w", err)
	}
	private, isMLDSA := parsed.(*mldsa.PrivateKey)
	if !isMLDSA {
		return errors.New("signing key is not an ML-DSA key")
	}
	message, err := directory.ReadFile("message")
	if err != nil {
		return fmt.Errorf("read message: %w", err)
	}
	public, err := jose.NewPublicKey("", private.PublicKey())
	if err != nil {
		return err
	}
	mu, err := jose.ExternalMu(public, message)
	if err != nil {
		return err
	}
	signature, err := private.Sign(nil, mu, crypto.MLDSAMu)
	if err != nil {
		return fmt.Errorf("sign: %w", err)
	}
	return errors.Join(
		directory.WriteFile("mu", mu, 0o600),
		directory.WriteFile("signature", signature, 0o600),
	)
}

// verify checks the file signature over the file message with the key in signing.pub.
func verify(directory *os.Root) error {
	text, err := directory.ReadFile("signing.pub")
	if err != nil {
		return fmt.Errorf("read key: %w", err)
	}
	block, _ := pem.Decode(text)
	if block == nil {
		return errors.New("public key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse key: %w", err)
	}
	public, err := jose.NewPublicKey("", parsed)
	if err != nil {
		return err
	}
	message, errMessage := directory.ReadFile("message")
	signature, errSignature := directory.ReadFile("signature")
	if err := errors.Join(errMessage, errSignature); err != nil {
		return fmt.Errorf("read signature: %w", err)
	}
	return public.Verify(message, signature)
}
