// Signatures by K18: the component prepares the hash, the external μ or the statement, so K18 never
// gets the content (K18 LLD 4.2 and 4.11).

package keys

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxStatement is the size of what Ed25519 can sign (contract, SignRequest.message).
const maxStatement = 4 << 10

var encoding = base64.RawURLEncoding

// signRequest is the body of the operation sign.
type signRequest struct {
	Purpose       string         `json:"purpose"`
	Key           string         `json:"key"`
	Algorithm     jose.Algorithm `json:"algorithm"`
	Hash          wire.Hash      `json:"hash,omitzero"`
	Message       string         `json:"message,omitzero"`
	Mu            string         `json:"mu,omitzero"`
	Additional    jose.Algorithm `json:"additional,omitzero"`
	AdditionalKey string         `json:"additional_key,omitzero"`
}

// made is one signature of an answer.
type made struct {
	Key       string         `json:"key"`
	Algorithm jose.Algorithm `json:"algorithm"`
	Signature string         `json:"signature"`
}

// Signer signs with the post-quantum key of a purpose that has no other, e.g. for tokens and task plans.
func (s *Service) Signer(purpose string) jose.Signer {
	return signer{service: s, purpose: purpose}
}

// DualSigner signs with both keys of a purpose whose signatures are verified for years.
func (s *Service) DualSigner(purpose string) jose.DualSigner {
	return signer{service: s, purpose: purpose, pair: true}
}

// signer signs for one purpose.
type signer struct {
	service *Service
	purpose string
	// pair says that the purpose has a classical and a post-quantum key.
	pair bool
}

// SigningKey implements jose.Signer.
func (s signer) SigningKey(ctx context.Context) (jose.KeyInfo, error) {
	return s.active(ctx, jose.MLDSA65, jose.MLDSA87)
}

// SigningKeys implements jose.DualSigner.
func (s signer) SigningKeys(ctx context.Context) (classical, postQuantum jose.KeyInfo, err error) {
	if classical, err = s.active(ctx, jose.EdDSA, jose.ES256); err != nil {
		return jose.KeyInfo{}, jose.KeyInfo{}, err
	}
	postQuantum, err = s.SigningKey(ctx)
	return classical, postQuantum, err
}

// active returns the key K18 signs with, for the first of the algorithms the purpose has. Between the lock of a
// key and its next version, for a few seconds, there is none (K18 LLD 4.7). A set from that time is read again, and
// as long as K18 names no key the component halts.
//
// K18 does not publish a locked key, so a set never says that one is missing. A purpose that has no pair has keys of
// one algorithm. So if another one is active there, the caller asks for the wrong algorithm, and waiting would not
// help. Of a pair one key can be locked while the other one is active; that is a halt.
func (s signer) active(ctx context.Context, algorithms ...jose.Algorithm) (jose.KeyInfo, error) {
	begun := time.Now()
	set, err := s.service.KeySet(ctx, s.purpose)
	if err != nil {
		return jose.KeyInfo{}, err
	}
	if key, found := firstActive(set, algorithms); found {
		return key, nil
	}
	if set, err = s.service.KeySetSince(ctx, s.purpose, begun); err != nil {
		return jose.KeyInfo{}, err
	}
	if key, found := firstActive(set, algorithms); found {
		return key, nil
	}
	missing := fmt.Errorf("%s has no active key for %v", s.purpose, algorithms)
	if !s.pair && slices.ContainsFunc(set.All(), func(key jose.PublicKey) bool { return key.Active }) {
		return jose.KeyInfo{}, s.service.unusable(missing)
	}
	return jose.KeyInfo{}, s.keyless(missing)
}

// keyless is the halt of a purpose for which K18 has no key that signs.
func (s signer) keyless(cause error) error {
	return s.service.catalogue.New("halted.keys", problem.WithProvider("k18"), problem.WithCause(cause))
}

// firstActive returns the active key for the first of the algorithms that has one.
func firstActive(set jose.KeySet, algorithms []jose.Algorithm) (jose.KeyInfo, bool) {
	for _, algorithm := range algorithms {
		if key, found := set.Active(algorithm); found {
			return jose.KeyInfo{KeyID: key.KeyID, Algorithm: key.Algorithm}, true
		}
	}
	return jose.KeyInfo{}, false
}

// refused returns the error for a signature that K18 did not make with some keys. When K18 says that one of them
// signs no more, the set in memory can be from before an emergency rotation. The keys are read again then, and the
// error is jose.ErrKeyReplaced if others sign now. A key is halted as long as somebody looks into the matter, and
// locked afterwards, so K18 gives one of two reasons. It gives the first one for every other halt as well, and
// then the keys are the same as before. If no key has taken the place of a named one, the component halts: K18
// refuses the key and not the component, also when the halt of the key has ended.
func (s signer) refused(ctx context.Context, err error, named ...jose.PublicKey) error {
	reason, answered := client.Received(err)
	if !answered || reason.Code != "k18.halted.halt" && reason.Code != "k18.forbidden.state" {
		return err
	}
	set, failure := s.service.KeySetSince(ctx, s.purpose, time.Now())
	if failure != nil {
		return failure
	}
	replaced := false
	for _, key := range named {
		now, found := set.Active(key.Algorithm)
		if !found {
			return s.keyless(fmt.Errorf("%s has no active key for %s: %w", s.purpose, key.Algorithm, err))
		}
		replaced = replaced || now.KeyID != key.KeyID
	}
	if replaced {
		return fmt.Errorf("%w: %w", jose.ErrKeyReplaced, err)
	}
	return err
}

// Sign implements jose.Signer.
func (s signer) Sign(ctx context.Context, key jose.KeyInfo, message []byte) ([]byte, error) {
	public, mu, err := s.representative(ctx, key, message)
	if err != nil {
		return nil, err
	}
	signature, _, err := s.request(ctx, signRequest{
		Purpose: s.purpose, Key: key.KeyID, Algorithm: key.Algorithm, Mu: mu,
	})
	if err != nil {
		return nil, s.refused(ctx, err, public)
	}
	return s.accept(public, message, signature)
}

// ExternalSigner signs with the ES256 key of a purpose, for a system outside the platform that cannot
// verify ML-DSA. Every use is an exception that the component registers (guideline 7.6).
func (s *Service) ExternalSigner(purpose string) jose.Signer {
	return externalSigner{signer{service: s, purpose: purpose}}
}

// externalSigner signs for one purpose with ES256.
type externalSigner struct{ signer }

// SigningKey implements jose.Signer.
func (e externalSigner) SigningKey(ctx context.Context) (jose.KeyInfo, error) {
	return e.active(ctx, jose.ES256)
}

// Sign implements jose.Signer.
func (e externalSigner) Sign(ctx context.Context, key jose.KeyInfo, message []byte) ([]byte, error) {
	public, err := e.find(ctx, key)
	if err != nil {
		return nil, err
	}
	signature, _, err := e.request(ctx, signRequest{
		Purpose: e.purpose, Key: key.KeyID, Algorithm: key.Algorithm, Hash: wire.SHA256(message),
	})
	if err != nil {
		return nil, e.refused(ctx, err, public)
	}
	return e.accept(public, message, signature)
}

// SignBoth implements jose.DualSigner.
func (s signer) SignBoth(
	ctx context.Context, request jose.DualRequest,
) (classical, postQuantum []byte, err error) {
	first, err := s.find(ctx, request.Classical)
	if err != nil {
		return nil, nil, err
	}
	second, mu, err := s.representative(ctx, request.PostQuantum, request.PostQuantumInput)
	if err != nil {
		return nil, nil, err
	}
	body := signRequest{
		Purpose: s.purpose, Key: first.KeyID, Algorithm: first.Algorithm, Mu: mu,
		Additional: second.Algorithm, AdditionalKey: second.KeyID,
	}
	switch {
	case first.Algorithm == jose.ES256:
		body.Hash = wire.SHA256(request.ClassicalInput)
	case first.Algorithm == jose.EdDSA && len(request.ClassicalInput) <= maxStatement:
		body.Message = encoding.EncodeToString(request.ClassicalInput)
	default:
		return nil, nil, s.service.defect(fmt.Errorf("%s cannot sign %d bytes for %s; sign a statement with the hash",
			first.Algorithm, len(request.ClassicalInput), s.purpose))
	}
	one, other, err := s.request(ctx, body)
	if err != nil {
		return nil, nil, s.refused(ctx, err, first, second)
	}
	if classical, err = s.accept(first, request.ClassicalInput, one); err != nil {
		return nil, nil, err
	}
	postQuantum, err = s.accept(second, request.PostQuantumInput, other)
	return classical, postQuantum, err
}

// find returns the public key a caller has chosen. It is gone when the set was renewed after the choice and K18
// has locked the key; the caller then chooses again.
func (s signer) find(ctx context.Context, key jose.KeyInfo) (jose.PublicKey, error) {
	set, err := s.service.KeySet(ctx, s.purpose)
	if err != nil {
		return jose.PublicKey{}, err
	}
	public, found := set.Find(key.KeyID)
	if !found || public.Algorithm != key.Algorithm {
		return jose.PublicKey{}, fmt.Errorf("%w: %w", jose.ErrKeyReplaced,
			s.service.defect(fmt.Errorf("%s has no key %.120q", s.purpose, key.KeyID)))
	}
	return public, nil
}

// representative returns an ML-DSA key and the external μ of a message for it.
func (s signer) representative(
	ctx context.Context, key jose.KeyInfo, message []byte,
) (jose.PublicKey, string, error) {
	public, err := s.find(ctx, key)
	if err != nil {
		return jose.PublicKey{}, "", err
	}
	mu, err := jose.ExternalMu(public, message)
	if err != nil {
		return jose.PublicKey{}, "", s.service.defect(err)
	}
	return public, encoding.EncodeToString(mu), nil
}

// request asks K18 for one signature or, for a dual purpose, for two.
func (s signer) request(ctx context.Context, body signRequest) (first, additional made, err error) {
	ctx, cancel := account(ctx, s.purpose)
	defer cancel()
	var answer struct {
		Key        string         `json:"key"`
		Algorithm  jose.Algorithm `json:"algorithm"`
		Signature  string         `json:"signature"`
		Additional made           `json:"additional"`
	}
	if _, err := s.service.calls.Call(ctx, "sign", client.Input{Body: body}, &answer); err != nil {
		return made{}, made{}, err
	}
	return made{answer.Key, answer.Algorithm, answer.Signature}, answer.Additional, nil
}

// accept checks a signature before anybody gets it: a wrong one is found here and not at a verifier
// years later.
func (s signer) accept(key jose.PublicKey, message []byte, answer made) ([]byte, error) {
	signature, err := encoding.DecodeString(answer.Signature)
	if err == nil && answer.Key == key.KeyID && answer.Algorithm == key.Algorithm {
		err = key.Verify(message, signature)
	} else {
		err = fmt.Errorf("signature by %.120q with %.20q: %w", answer.Key, answer.Algorithm, jose.ErrSignature)
	}
	if err != nil {
		return nil, s.service.unusable(fmt.Errorf("signature for %s: %w", s.purpose, err))
	}
	return signature, nil
}
