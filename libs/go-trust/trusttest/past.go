// What the stand-in for K18 says about keys that are locked, and which signatures it has made (K18 LLD 4.7).

package trusttest

import (
	"context"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// confirmed are the purposes whose key rule says `confirm`.
var confirmed = []string{"k13.checkpoint"}

// lockedKey is a key that was locked, in the form of the contract.
type lockedKey struct {
	Key jose.PublicKey `json:"key"`
	At  wire.Timestamp `json:"locked_at,omitzero"`
}

// claimed is a signature as the journal keeps it.
type claimed struct {
	Key       string    `json:"key"`
	Input     wire.Hash `json:"input"`
	Signature wire.Hash `json:"signature"`
}

// record is the entry about the signatures of one call.
type record struct {
	signatures []claimed
	place      map[string]any
	at         wire.Timestamp
}

// ForgetSignatures lets the journal lose every signature that was made so far, as after a restore.
func (v *Vault) ForgetSignatures() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.records = nil
}

// remember keeps which signatures a call has got. The caller holds the lock.
func (v *Vault) remember(order signOrder, place map[string]any, answers ...map[string]any) error {
	made := make([]claimed, 0, len(answers))
	for _, answer := range answers {
		var input []byte
		var err error
		one := claimed{Key: answer["key"].(string), Input: order.Hash}
		switch answer["algorithm"] {
		case jose.MLDSA65:
			input, err = base64.RawURLEncoding.DecodeString(order.Mu)
			one.Input = wire.SHA256(input)
		case jose.EdDSA:
			input, err = base64.RawURLEncoding.DecodeString(order.Message)
			one.Input = wire.SHA256(input)
		}
		if err != nil {
			return err
		}
		signature, err := base64.RawURLEncoding.DecodeString(answer["signature"].(string))
		if err != nil {
			return err
		}
		one.Signature = wire.SHA256(signature)
		made = append(made, one)
	}
	v.records = append(v.records, record{inOrder(made), place, wire.Now()})
	return nil
}

// inOrder sorts signatures, because a question can have them in any order.
func inOrder(signatures []claimed) []claimed {
	slices.SortFunc(signatures, func(a, b claimed) int { return strings.Compare(a.Key, b.Key) })
	return signatures
}

// lockedKeys answers for the operation getLockedKeys. As long as a halt lasts, the lock has no time.
func (v *Vault) lockedKeys(_ context.Context, request *server.Request) (*server.Answer, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.failure != "" {
		return nil, v.catalogue.New(v.failure)
	}
	purpose := request.Path["purpose"]
	if !slices.Contains(confirmed, purpose) {
		return nil, v.catalogue.New("invalid.not_found")
	}
	locked := slices.Clone(v.past[purpose])
	for index := range locked {
		if v.locked[locked[index].Key.KeyID] == "halted.halt" {
			locked[index].At = wire.Timestamp{}
		}
	}
	return server.JSON(http.StatusOK, map[string]any{"locked": append([]lockedKey{}, locked...)}), nil
}

// confirm answers for the operation confirmSignatures.
func (v *Vault) confirm(_ context.Context, request *server.Request) (*server.Answer, error) {
	var question struct {
		Purpose    string    `json:"purpose"`
		Signatures []claimed `json:"signatures"`
	}
	if err := request.Decode(&question); err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.failure != "" {
		return nil, v.catalogue.New(v.failure)
	}
	if !slices.Contains(confirmed, question.Purpose) {
		return nil, v.catalogue.New("invalid.not_found")
	}
	asked := inOrder(question.Signatures)
	for _, each := range v.records {
		if slices.Equal(each.signatures, asked) {
			return server.JSON(http.StatusOK, map[string]any{
				"result": "made", "time": each.at, "journal": each.place,
			}), nil
		}
	}
	return server.JSON(http.StatusOK, map[string]any{"result": "not_found"}), nil
}
