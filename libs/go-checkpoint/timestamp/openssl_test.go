// OpenSSL is the second opinion: it answers a question of this package, and it reads an answer of the
// authority with which all other tests work. Without it they would only show that this package agrees with
// itself. It is on every machine of CI.

package timestamp_test

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
)

// configuration lets OpenSSL put everything into its answer that the standard allows.
const configuration = `
[tsa]
default_tsa = authority
[authority]
serial = serial
signer_digest = sha256
default_policy = 1.2.3.4.1
digests = sha256
accuracy = secs:1, millisecs:500, microsecs:100
clock_precision_digits = 3
ordering = yes
tsa_name = yes
ess_cert_id_chain = yes
ess_cert_id_alg = sha256
`

// workshop is a directory with the files OpenSSL needs.
type workshop string

// put writes a file.
func (w workshop) put(t *testing.T, name string, content []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(string(w), name), content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// run calls OpenSSL and returns what it says.
func (w workshop) run(t *testing.T, arguments string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "openssl", strings.Fields(arguments)...) //nolint:gosec // constants
	command.Dir = string(w)
	said, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("openssl %s: %v\n%s", arguments, err, said)
	}
	return string(said)
}

// open returns a directory with the certificates of an authority and a question to it.
func open(t *testing.T, authority *timestamptest.Authority) (workshop, *timestamp.Query, []byte) {
	t.Helper()
	query, err := timestamp.NewQuery(text)
	if err != nil {
		t.Fatal(err)
	}
	question, err := query.Question()
	if err != nil {
		t.Fatal(err)
	}
	here := workshop(t.TempDir())
	here.put(t, "root.pem", authority.Trusted)
	here.put(t, "question", question)
	return here, query, question
}

func TestTheAnswerOfOpenSSLCounts(t *testing.T) {
	authority := timestamptest.New(t)
	here, query, _ := open(t, authority)
	signer := authority.Signer()
	key, err := x509.MarshalPKCS8PrivateKey(signer.Key)
	if err != nil {
		t.Fatal(err)
	}
	here.put(t, "signer.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signer.Certificate.Raw}))
	here.put(t, "signer.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	here.put(t, "authority.cnf", []byte(configuration))
	before := time.Now().Add(-time.Second)
	here.run(t, "ts -reply -config authority.cnf -queryfile question -signer signer.pem -inkey signer.key "+
		"-chain root.pem -out answer")
	answer, err := os.ReadFile(filepath.Join(string(here), "answer"))
	if err != nil {
		t.Fatal(err)
	}
	stamp, err := query.Read(answer, trust(t, authority))
	if err != nil {
		t.Fatal(err)
	}
	if stamp.Time.Before(before) || stamp.Time.After(time.Now()) || !stamp.Signer.Equal(signer.Certificate) {
		t.Errorf("stamp of %s by %q", stamp.Time, stamp.Signer.Subject)
	}
}

func TestOpenSSLTrustsTheAuthorityOfTheTests(t *testing.T) {
	authority := timestamptest.New(t)
	here, _, question := open(t, authority)
	answer, err := authority.Answer(question)
	if err != nil {
		t.Fatal(err)
	}
	here.put(t, "answer", answer)
	said := here.run(t, "ts -verify -queryfile question -in answer -CAfile root.pem")
	if !strings.Contains(said, "Verification: OK") {
		t.Errorf("OpenSSL says %q", said)
	}
}
