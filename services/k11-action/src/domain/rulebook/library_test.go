package rulebook

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// installation keeps documents as its database does, signs them and says what K03 decides.
type installation struct {
	documents []Document
	// signed are the statements that were signed.
	signed []string
	// refusal is why K13 takes no entry, if it does not.
	refusal error
	// result is what K03 says, and asked is what it was asked last.
	result string
	asked  decision.Question
}

// with returns the library of a program that has these rules.
func (i *installation) with(rules ...*Rule) *Library {
	return &Library{Product: rules, Shelf: i, Signer: i, Rights: i, Now: time.Now}
}

// Active implements Shelf.
func (i *installation) Active(context.Context) ([]Document, error) {
	return slices.DeleteFunc(slices.Clone(i.documents), func(each Document) bool { return each.State != Active }), nil
}

// Of implements Shelf.
func (i *installation) Of(_ context.Context, area wire.Area) ([]Document, error) {
	return slices.DeleteFunc(slices.Clone(i.documents), func(each Document) bool {
		return each.Area != "" && each.Area != area
	}), nil
}

// Adopt implements Shelf.
func (i *installation) Adopt(_ context.Context, fresh []Document) error {
	for _, each := range fresh {
		for index, older := range i.documents {
			if older.ID == each.ID {
				i.documents[index].State = Superseded
			}
		}
		i.documents = append(i.documents, each)
	}
	return nil
}

// Prove implements Shelf.
func (i *installation) Prove(context.Context) error {
	if i.refusal != nil {
		return i.refusal
	}
	for index := range i.documents {
		i.documents[index].Evidence = wire.EvidenceRef{Sequence: uint64(index) + 1, Hash: wire.SHA256(nil)}
	}
	return nil
}

// SigningKeys implements jose.DualSigner.
func (i *installation) SigningKeys(context.Context) (classical, postQuantum jose.KeyInfo, err error) {
	classical = jose.KeyInfo{KeyID: "one", Algorithm: jose.EdDSA}
	return classical, jose.KeyInfo{KeyID: "other", Algorithm: jose.MLDSA65}, nil
}

// SignBoth implements jose.DualSigner.
func (i *installation) SignBoth(
	_ context.Context, request jose.DualRequest,
) (classical, postQuantum []byte, err error) {
	_, payload, _ := strings.Cut(string(request.ClassicalInput), ".")
	statement, err := base64.RawURLEncoding.DecodeString(payload)
	i.signed = append(i.signed, string(statement))
	return []byte("one"), []byte("other"), err
}

// Decide implements Rights.
func (i *installation) Decide(_ context.Context, question decision.Question) (decision.Decision, error) {
	i.asked = question
	return decision.Decision{Result: i.result}, nil
}

// numbered returns a version of a rule of the product.
func numbered(id string, version int) *Rule {
	made := &Rule{Content: Content{ID: id, Tier: TierDefault}, Version: version}
	made.Hash = wire.SHA256([]byte(made.Name()))
	return made
}

// names returns the names of documents.
func names(documents []Document) string {
	found := make([]string, len(documents))
	for index, each := range documents {
		found[index] = fmt.Sprintf("%s@%d", each.ID, each.Version)
	}
	slices.Sort(found)
	return strings.Join(found, " ")
}

func TestARuleOfTheProductIsSignedOnce(t *testing.T) {
	here, product := &installation{}, shippedRules(t)
	library := here.with(product...)
	for range 2 {
		if err := library.Adopt(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	found, err := library.InForce(t.Context())
	if err != nil || len(found) != len(product) || len(here.signed) != len(product) {
		t.Fatalf("%d rules in force with %d signatures instead of %d, %v",
			len(found), len(here.signed), len(product), err)
	}
	for index, rule := range product {
		statement := fmt.Sprintf(`{"area":"","hash":%q,"id":%q,"version":%d}`, rule.Hash, rule.ID, rule.Version)
		signature := found[index].Signature
		if here.signed[index] != statement || signature.Payload != "" || len(signature.Signatures) != 2 {
			t.Errorf("%s is signed as %s", rule.Name(), here.signed[index])
		}
	}
}

func TestANewVersionOfTheProductBringsItsRulesIntoForce(t *testing.T) {
	here := &installation{}
	if err := here.with(numbered("default.a", 1), numbered("default.b", 1)).Adopt(t.Context()); err != nil {
		t.Fatal(err)
	}
	newer := here.with(numbered("default.a", 2), numbered("default.b", 1), numbered("default.c", 1))
	if err := newer.Adopt(t.Context()); err != nil {
		t.Fatal(err)
	}
	found, err := newer.InForce(t.Context())
	if err != nil || names(found) != "default.a@2 default.b@1 default.c@1" || len(here.signed) != 4 {
		t.Errorf("%s after %d signatures, %v", names(found), len(here.signed), err)
	}
}

func TestAProgramThatDoesNotHaveTheRulesInForceDoesNotStart(t *testing.T) {
	here := &installation{}
	if err := here.with(numbered("default.a", 2), numbered("default.b", 1)).Adopt(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A rule of an area says nothing about the program.
	partners := Document{Content: Content{ID: "sales.partners", Area: "sales"}, State: Active}
	here.documents = append(here.documents, partners)
	changed := numbered("default.b", 1)
	changed.Hash = wire.SHA256(nil)
	for name, rules := range map[string][]*Rule{
		"an older version":               {numbered("default.a", 1), numbered("default.b", 1)},
		"a rule less":                    {numbered("default.a", 2)},
		"another rule under the version": {numbered("default.a", 2), changed},
	} {
		if err := here.with(rules...).Adopt(t.Context()); !errors.Is(err, ErrOtherRules) || len(here.signed) != 2 {
			t.Errorf("%s: %v after %d signatures", name, err, len(here.signed))
		}
	}
	if err := here.with(numbered("default.a", 2), numbered("default.b", 1)).Adopt(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestNobodyGetsARuleBeforeItsEntry(t *testing.T) {
	silent := errors.New("k13 does not answer")
	here := &installation{refusal: silent, result: "allow"}
	library := here.with(numbered("default.a", 1), numbered("default.b", 1))
	if err := library.Adopt(t.Context()); !errors.Is(err, silent) {
		t.Errorf("in force without an entry: %v", err)
	}
	if found, err := library.InForce(t.Context()); !errors.Is(err, silent) || found != nil {
		t.Errorf("a guardian gets %s, %v", names(found), err)
	}
	if found, err := library.Read(t.Context(), "sales"); !errors.Is(err, silent) || found != nil {
		t.Errorf("a person gets %s, %v", names(found), err)
	}
	here.refusal = nil
	if err := library.Adopt(t.Context()); err != nil || len(here.signed) != 2 {
		t.Errorf("%d signatures, %v", len(here.signed), err)
	}
}

func TestPeopleReadTheRulesOfTheirArea(t *testing.T) {
	here := &installation{result: "allow"}
	library := here.with(numbered("default.a", 1))
	if err := library.Adopt(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, area := range []wire.Area{"sales", "finance"} {
		here.documents = append(here.documents, Document{
			Content: Content{ID: string(area) + ".own", Area: area}, Version: 3, State: Active,
		})
	}
	found, err := library.Read(t.Context(), "sales")
	if err != nil || names(found) != "default.a@1 sales.own@3" {
		t.Errorf("%s, %v", names(found), err)
	}
	about := here.asked.Resource
	asked := fmt.Sprintf("%s on %s %s of %s", here.asked.Action, about.Type, about.ID, about.Attributes["area"])
	if asked != "rule.read on RuleSet sales of sales" {
		t.Errorf("K03 is asked about %s", asked)
	}
	if found, err := library.Version(t.Context(), "sales", "sales.own", 3); err != nil || found.Area != "sales" {
		t.Errorf("%s, %v", found.ID, err)
	}
	for id, number := range map[string]int{"sales.own": 2, "finance.own": 3} {
		if _, err := library.Version(t.Context(), "sales", id, number); !errors.Is(err, ErrNoDocument) {
			t.Errorf("%s@%d: %v", id, number, err)
		}
	}
	here.result = "deny"
	if found, err := library.Read(t.Context(), "sales"); !errors.Is(err, ErrNotAllowed) || found != nil {
		t.Errorf("%s, %v", names(found), err)
	}
}
