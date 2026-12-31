// What the key service does for the components (K18 LLD 4). They use it through libs/go-trust/keys: this
// client prepares what is signed, checks every signature and encrypts with data keys, so that K18 never gets
// the content. Only with both sides as they are shipped is it certain that they mean the same.

package checks

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// content is what the components sign and encrypt, and place is where they keep it.
	content = "what a component signs or encrypts on the stand"
	place   = "stand"
	// signedType says what a signature of this check is for, so that nobody takes it for a token.
	signedType = "stand+jws"
	// notYours is the answer to a component, or to somebody behind it, that the key rules do not name.
	notYours = "k18.forbidden.rule"
)

//go:embed generated/k18.key-rules.v1.json
var shippedRules []byte

// rule says what a purpose of the key service is for and which component uses it.
type rule struct {
	Purpose    string           `json:"purpose"`
	Algorithms []jose.Algorithm `json:"algorithms"`
	Sign       []string         `json:"sign"`
	Wrap       []string         `json:"wrap"`
	Ring       string           `json:"ring"`
	// OnRequest means that there is no key before the component has asked for one.
	OnRequest bool `json:"on_request"`
}

// readRules returns the key rules that K18 is shipped with.
func readRules() ([]rule, error) {
	var document struct {
		Content struct {
			Rules []rule `json:"rules"`
		} `json:"content"`
	}
	if err := json.Unmarshal(shippedRules, &document); err != nil {
		return nil, fmt.Errorf("read the key rules: %w", err)
	}
	return document.Content.Rules, nil
}

// user returns the unit or component that signs or encrypts for a purpose, or nothing when only K18 does.
func (r rule) user() string {
	if users := slices.Concat(r.Sign, r.Wrap); len(users) > 0 {
		return users[0]
	}
	return ""
}

// stranger returns a component that has nothing to do with a purpose.
func (r rule) stranger() string {
	if strings.HasPrefix(r.Purpose, "k03.") {
		return "k05"
	}
	return "k03"
}

// Keys checks that every purpose of the key rules serves its component and nobody else. Then it looks at the
// keys of people: those of the evidence chain end with a signed certificate, and those that are bound to a
// person open only for this person. All of it has to get into the evidence chain with the journal of K18.
func Keys(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	if err := stand.Ready(ctx); err != nil {
		return fmt.Errorf("not every unit can do its work:\n%w", err)
	}
	calls := callers{stand: stand, units: units}
	if err := calls.released(ctx); err != nil {
		return err
	}
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	used, err := calls.journaled(ctx)
	if err != nil {
		return fmt.Errorf("the first use of a key: %w", err)
	}
	return errors.Join(calls.purposes(ctx), calls.ended(ctx), calls.personal(ctx), calls.takenOver(ctx, used))
}

// keyService gives a component its keys. It needs tokens only for the keys of people.
func (c callers) keyService(ctx context.Context, as string, tokens client.Tokens) (*keys.Service, error) {
	own, err := c.stand.Identity(ctx, as)
	if err != nil {
		return nil, err
	}
	component, _, _ := strings.Cut(as, "-")
	catalogue := problem.Shared(component)
	provider := keys.Provider(c.stand.Address(c.units.Provider(keyContract)))
	return keys.NewService(client.New(provider, own.Transport(provider.Workload), catalogue, tokens), catalogue), nil
}

// purposes lets every component use its keys, except those of people.
func (c callers) purposes(ctx context.Context) error {
	rules, err := readRules()
	if err != nil {
		return err
	}
	var faults []error
	var waiting []string
	served := 0
	for _, each := range rules {
		if each.Ring != "" || each.user() == "" {
			continue
		}
		err := c.serves(ctx, each)
		refusal, refused := client.Received(err)
		switch {
		case err == nil:
			served++
		case refused && each.OnRequest && refusal.HasReason("invalid.not_found"):
			waiting = append(waiting, each.Purpose)
		default:
			faults = append(faults, fmt.Errorf("%s for %s: %w", each.Purpose, each.user(), err))
		}
	}
	fmt.Printf("%d purposes of the key service serve their components, %d do not; without a key until a component "+
		"asks for one: %s\n", served, len(faults), strings.Join(waiting, ", "))
	if served == 0 {
		faults = append(faults, errors.New("no key was used"))
	}
	return errors.Join(faults...)
}

// serves lets the component of a purpose use its keys, and makes sure that another one cannot.
func (c callers) serves(ctx context.Context, each rule) error {
	own, ownErr := c.keyService(ctx, each.user(), nil)
	other, otherErr := c.keyService(ctx, each.stranger(), nil)
	if err := errors.Join(ownErr, otherErr); err != nil {
		return err
	}
	if len(each.Algorithms) == 0 {
		kept, err := seal(ctx, own, each.Purpose, "")
		if err != nil {
			return err
		}
		return errors.Join(kept.open(ctx, own), expected(kept.open(ctx, other), notYours))
	}
	// The verification keys are for everybody.
	published, err := other.KeySet(ctx, each.Purpose)
	if err != nil {
		return err
	}
	return errors.Join(
		signs(ctx, own, each, published), expected(signs(ctx, other, each, published), notYours))
}

// signs makes a signature with all algorithms of a purpose and checks it with the published keys.
func signs(ctx context.Context, by *keys.Service, each rule, published jose.KeySet) error {
	lookup := jose.KeysOf(published, each.Purpose)
	if len(each.Algorithms) > 1 {
		set, err := jose.SignSet(ctx, by.DualSigner(each.Purpose), []byte(content))
		if err == nil {
			_, err = set.Verify(nil, lookup)
		}
		return err
	}
	signer := by.Signer(each.Purpose)
	if !each.Algorithms[0].IsPostQuantum() {
		signer = by.ExternalSigner(each.Purpose)
	}
	text, err := jose.SignCompact(ctx, signer, jose.Header{Type: signedType}, []byte(content))
	if err == nil {
		_, err = jose.VerifyCompact(text, jose.Expectation{
			Type: signedType, Algorithms: each.Algorithms, Key: lookup,
		})
	}
	return err
}

// sealed is what a component stores: encrypted data, and the key for it that only K18 can unwrap.
type sealed struct {
	key     wire.KeyRef
	wrapped []byte
	data    []byte
}

// seal encrypts the content with a new data key of a purpose, or of a ring.
func seal(ctx context.Context, by *keys.Service, purpose, ring string) (sealed, error) {
	key, err := by.NewDataKey(ctx, purpose, ring, place)
	if err != nil {
		return sealed{}, err
	}
	data, err := key.Seal([]byte(content), place)
	return sealed{key.Key, key.Wrapped, data}, err
}

// open gets the data key from K18 again and reads the content with it.
func (s sealed) open(ctx context.Context, by *keys.Service) error {
	key, err := by.OpenDataKey(ctx, s.key, s.wrapped, place)
	if err != nil {
		return err
	}
	data, err := key.Open(s.data, place)
	if err == nil && string(data) != content {
		err = errors.New("this is not what was encrypted")
	}
	return err
}
