package databases

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

// What client and server say in the example of RFC 7677, section 3, for the password "pencil".
const (
	exampleSalt  = "W22ZaJ0SNY7soEsUEjb6gQ=="
	exampleNonce = "rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0"
	exampleTalk  = "n=user,r=rOprNGfwEbeRWgbNEkqO,r=" + exampleNonce + ",s=" + exampleSalt + ",i=4096,c=biws,r=" +
		exampleNonce
	exampleProof  = "dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="
	exampleAnswer = "6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4="
)

// decode returns the bytes of a text in Base64.
func decode(t *testing.T, text string) []byte {
	t.Helper()
	content, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// With the verifier, a server must accept the proof of the client in the published example, and must give the
// published answer. Both are computed here as RFC 5802, section 3, says it for the server.
func TestAVerifierFitsThePublishedExample(t *testing.T) {
	made, err := verifier("pencil", decode(t, exampleSalt))
	if err != nil {
		t.Fatal(err)
	}
	keys, found := strings.CutPrefix(made, "SCRAM-SHA-256$4096:"+exampleSalt+"$")
	stored, server, both := strings.Cut(keys, ":")
	if !found || !both {
		t.Fatalf("the verifier has another form: %s", made)
	}
	client := sign(decode(t, stored), exampleTalk)
	for index, each := range decode(t, exampleProof) {
		client[index] ^= each
	}
	if accepted := sha256.Sum256(client); !hmac.Equal(accepted[:], decode(t, stored)) {
		t.Error("a server with this verifier refuses the client of the example")
	}
	if answer := sign(decode(t, server), exampleTalk); !hmac.Equal(answer, decode(t, exampleAnswer)) {
		t.Error("a server with this verifier gives another answer than that of the example")
	}
}

func TestEveryPasswordIsAnotherOne(t *testing.T) {
	first, second := newPassword(), newPassword()
	if len(first) != 2*passwordBytes || first == second {
		t.Errorf("two passwords have %d and %d characters, the same: %t", len(first), len(second), first == second)
	}
	for text, own := range map[string]bool{
		first: true, "": false, first[1:]: false, first[2:]: false, first + "00": false,
		strings.Repeat("A", len(first)): false, strings.Repeat("x", len(first)): false,
	} {
		if isOwn(text) != own {
			t.Errorf("it is not clear whether %d characters are a password of this package", len(text))
		}
	}
}
