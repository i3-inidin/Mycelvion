package receipts_test

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/receipts"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// The executor gets its receipts from here.
var _ execution.Receipts = (*receipts.Receipts)(nil)

// about returns an execution that is about to begin.
func about() execution.Execution {
	return execution.Execution{
		ID: wire.NewID(), Started: time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC),
		Rulebook: "0123456789abcdef", Sent: wire.SHA256([]byte("a mail with its bodies")),
		Declared: declaration.Declaration{
			ID: wire.NewID(), Action: "mail.send", Target: "smtp:mailbox/self", Params: wire.SHA256([]byte("a mail")),
			Token: declaration.Token{ID: wire.NewID()},
		},
	}
}

// open returns the receipts of an instance, and the key service for whoever checks them.
func open(t *testing.T) (*trusttest.Kernel, *keys.Service, *receipts.Receipts) {
	t.Helper()
	kernel := trusttest.New(t)
	name, err := identity.NewName("mycelvion.example.org", "k11")
	if err != nil {
		t.Fatal(err)
	}
	service := keys.NewService(
		kernel.Client("k11", keys.Provider(kernel.Vault.Address), nil), servicetest.Catalogue(t, "k11"))
	return kernel, service, receipts.New(service.DualSigner(receipts.Purpose), name)
}

// A guardian gets the receipt in a header and knows only the contract and the published keys.
func TestAReceiptSaysWhatIsSent(t *testing.T) {
	_, service, made := open(t)
	begun := about()
	receipt, err := made.Sign(servicetest.Run(t), begun)
	if err != nil {
		t.Fatal(err)
	}
	header, err := receipt.Signed.HeaderForm()
	if err != nil {
		t.Fatal(err)
	}
	read, err := jose.ParseSignatureSetHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	set, err := service.KeySet(servicetest.Run(t), "k11.receipt")
	if err != nil {
		t.Fatal(err)
	}
	text, err := read.Verify(nil, jose.KeysOf(set, "k11.receipt"))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Hash != wire.SHA256(text) {
		t.Errorf("the hash is %s", receipt.Hash)
	}
	var said map[string]string
	if err := json.Unmarshal(text, &said); err != nil {
		t.Fatal(err)
	}
	for member, wanted := range map[string]string{
		"token": string(begun.Declared.Token.ID), "execution": string(begun.ID), "action": "mail.send",
		"target": "smtp:mailbox/self", "content_hash": string(begun.Sent), "params": string(begun.Declared.Params),
		"time": "2027-01-04T12:00:00.000Z", "gateway": "spiffe://mycelvion.example.org/k11",
		"rulebook": "0123456789abcdef",
	} {
		if said[member] != wanted {
			t.Errorf("%s is %q instead of %q", member, said[member], wanted)
		}
	}
}

func TestNothingIncompleteIsSigned(t *testing.T) {
	kernel, _, made := open(t)
	unnamed, unsent := about(), about()
	unnamed.Declared.Token.ID, unsent.Sent = "", ""
	for name, begun := range map[string]execution.Execution{"no token": unnamed, "no content": unsent} {
		if _, err := made.Sign(servicetest.Run(t), begun); err == nil {
			t.Errorf("%s gets a receipt", name)
		}
	}
	if used := kernel.Vault.Used("sign k11.receipt"); used != 0 {
		t.Errorf("K18 has signed %d times", used)
	}
}

func TestWithoutKeysThereIsNoReceipt(t *testing.T) {
	kernel, _, made := open(t)
	kernel.Vault.Fail("halted.provider")
	_, err := made.Sign(servicetest.Run(t), about())
	if failure, known := problem.As(err); !known || failure.Code != "k11.halted.keys" {
		t.Errorf("%v", err)
	}
}
