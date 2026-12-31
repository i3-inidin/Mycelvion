// The corpus of parameters: K11 and the translators of K20 have to get the same results from it.

package actiontype

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// corpusCase is one case of contracts/k11-parameter-corpus.yaml.
type corpusCase struct {
	Name         string         `json:"name"`
	Action       string         `json:"action"`
	Target       string         `json:"target"`
	Declared     jsontext.Value `json:"declared"`
	DeclaredText string         `json:"declared_text"`
	Normalised   jsontext.Value `json:"normalised"`
	Params       wire.Hash      `json:"params"`
	Bodies       []string       `json:"bodies"`
	ContentHash  wire.Hash      `json:"content_hash"`
	Member       string         `json:"member"`
}

// text returns what the agent sends.
func (c corpusCase) text() []byte {
	if c.DeclaredText != "" {
		return []byte(c.DeclaredText)
	}
	return c.Declared
}

// corpus reads the cases.
func corpus(t testing.TB) (accepted, refused []corpusCase) {
	t.Helper()
	text, err := os.ReadFile("testdata/generated/k11.parameter-corpus.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Content struct {
			Accepted []corpusCase `json:"accepted"`
			Refused  []corpusCase `json:"refused"`
		} `json:"content"`
	}
	if err := json.Unmarshal(text, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Content.Accepted) == 0 || len(parsed.Content.Refused) == 0 {
		t.Fatal("the corpus is empty")
	}
	return parsed.Content.Accepted, parsed.Content.Refused
}

// kind returns a type of the product.
func kind(t testing.TB, name string) *Type {
	t.Helper()
	found, ok := Product().Type(name)
	if !ok {
		t.Fatalf("there is no action type %s", name)
	}
	return found
}

func TestAcceptedParametersHaveOneForm(t *testing.T) {
	accepted, _ := corpus(t)
	for _, each := range accepted {
		t.Run(each.Name, func(t *testing.T) {
			found, err := kind(t, each.Action).Normalise(each.text(), each.Target)
			if err != nil {
				t.Fatal(err)
			}
			wanted, err := wire.CanonicalJSON(each.Normalised)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(found.JSON(), wanted) {
				t.Errorf("normal form\n%s\nwanted\n%s", found.JSON(), wanted)
			}
			if found.Hash() != each.Params {
				t.Errorf("hash %s, wanted %s", found.Hash(), each.Params)
			}
			// Whoever declares what a dry run has shown gets the same hash.
			if again, err := kind(t, each.Action).Normalise(found.JSON(), each.Target); err != nil ||
				again.Hash() != each.Params {
				t.Errorf("the normal form gets the hash %s: %v", again.Hash(), err)
			}
			var bodies []wire.Hash
			for _, body := range each.Bodies {
				bodies = append(bodies, wire.SHA256([]byte(body)))
			}
			if hash, err := found.ContentHash(bodies); err != nil || hash != each.ContentHash {
				t.Errorf("content hash %s, wanted %s: %v", hash, each.ContentHash, err)
			}
		})
	}
}

func TestRefusedParametersNameTheMemberAndNotItsValue(t *testing.T) {
	_, refused := corpus(t)
	for _, each := range refused {
		t.Run(each.Name, func(t *testing.T) {
			found, err := kind(t, each.Action).Normalise(each.text(), each.Target)
			fault, isFault := errors.AsType[*Fault](err)
			if !isFault {
				t.Fatalf("got %s and the error %v", found.text, err)
			}
			for _, member := range fault.Members {
				if place, _, _ := strings.Cut(member, " "); place != each.Member {
					t.Errorf("the fault is at %q, wanted %q", member, each.Member)
				}
			}
			for _, value := range []string{"example", "3704", "e\u0301", "bcc", "ceo"} {
				if strings.Contains(err.Error(), value) {
					t.Errorf("the fault repeats what the agent has sent: %v", err)
				}
			}
		})
	}
}

// The normal form of a normal form is itself: K11 reads it from its store, K20 out of a request.
func FuzzTheNormalFormIsStable(f *testing.F) {
	accepted, refused := corpus(f)
	for _, each := range append(accepted, refused...) {
		f.Add(each.Action, each.Target, each.text())
	}
	catalogue := Product()
	f.Fuzz(func(t *testing.T, action, target string, declared []byte) {
		found, ok := catalogue.Type(action)
		if !ok {
			return
		}
		first, err := found.Normalise(declared, target)
		if err != nil {
			if _, isFault := errors.AsType[*Fault](err); !isFault {
				t.Fatalf("not a fault of the sender: %v", err)
			}
			return
		}
		if text, err := wire.CanonicalJSON(first.JSON()); err != nil || !bytes.Equal(text, first.JSON()) {
			t.Errorf("the normal form is not canonical: %s, %v", first.JSON(), err)
		}
		second, err := found.Normalise(first.JSON(), target)
		if err != nil {
			t.Fatalf("the normal form is refused: %v", err)
		}
		if first.Hash() != second.Hash() {
			t.Errorf("the normal form changes from\n%s\nto\n%s", first.JSON(), second.JSON())
		}
	})
}
