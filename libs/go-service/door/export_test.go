// What the tests of this package share.

package door

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

// Bundle returns the content of a file with a certificate and its key.
func Bundle(t *testing.T, der []byte, private crypto.PrivateKey) []byte {
	t.Helper()
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	for kind, content := range map[string][]byte{"CERTIFICATE": der, "PRIVATE KEY": key} {
		if err := pem.Encode(&file, &pem.Block{Type: kind, Bytes: content}); err != nil {
			t.Fatal(err)
		}
	}
	return file.Bytes()
}
