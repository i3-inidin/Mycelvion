// The rule documents of the installation, and how those of the product come into force there (K11 LLD 3.2).

package rulebook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// SignedFor is the purpose of K18 under which K11 signs rule documents.
	SignedFor = "k11.rule-document"
	// OwnAccount is the purpose of what K11 does with the rules of the product when it starts.
	OwnAccount = "system.rulebook"
)

var (
	// ErrOtherRules means that this program would decide by other rules of the product than the guardians.
	ErrOtherRules = errors.New("a rule is in force that this program does not have")
	// ErrNotAllowed means that K03 does not let a person read the rules of an area.
	ErrNotAllowed = errors.New("this person may not read the rules of the area")
	// ErrNoDocument means that neither the area nor the product has such a version of a rule.
	ErrNoDocument = errors.New("the area has no such version of a rule")
)

// State is where a version of a document is in its life.
type State string

// The states that versions have so far. The others of the contract come with the rules of areas.
const (
	Active     State = "active"
	Superseded State = "superseded"
)

// Document is a version of a rule document as the installation keeps it.
type Document struct {
	Content
	Version int
	Hash    wire.Hash
	State   State
	// Changed is when the version got its state.
	Changed time.Time
	// Signature is that of both keys of K11 for rule documents over Statement.
	Signature jose.SignatureSet
	// Evidence is the entry about the version coming into force; missing until the evidence chain has it.
	Evidence wire.EvidenceRef
}

// Statement returns what the signature of a document is about. It has the hash of the content and not the
// content, so whoever evaluates the rule compares that first.
func (d Document) Statement() ([]byte, error) {
	return wire.Canonical(struct {
		Area    string    `json:"area"`
		Hash    wire.Hash `json:"hash"`
		ID      string    `json:"id"`
		Version int       `json:"version"`
	}{string(d.Area), d.Hash, d.ID, d.Version})
}

// Shelf keeps the documents.
type Shelf interface {
	// Active returns the documents in force of every area.
	Active(ctx context.Context) ([]Document, error)
	// Of returns every version of the documents of an area and of the product, the newest first.
	Of(ctx context.Context, area wire.Area) ([]Document, error)
	// Adopt stores documents that are in force from now on in place of their older versions, and with each an
	// entry for the evidence chain. What another instance has stored in the meantime stays as it is.
	Adopt(ctx context.Context, fresh []Document) error
	// Prove returns nil when the evidence chain has the entries of everything that was stored before.
	Prove(ctx context.Context) error
}

// Rights asks K03; decision.Client does.
type Rights interface {
	Decide(ctx context.Context, question decision.Question) (decision.Decision, error)
}

// Library has the rule documents, for guardians that evaluate them and for people who answer for them.
type Library struct {
	// Product are the rules that come with this version of the product.
	Product []*Rule
	Shelf   Shelf
	Signer  jose.DualSigner
	Rights  Rights
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time
}

// Adopt brings the rules of the product into force and returns when the evidence chain has them. An
// installation signs each version once. The error is ErrOtherRules when the program is older than the rules
// in force.
func (l *Library) Adopt(ctx context.Context) error {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(OwnAccount))
	defer cancel()
	active, err := l.Shelf.Active(ctx)
	if err != nil {
		return err
	}
	fresh, err := l.missing(active)
	if err != nil {
		return err
	}
	for index := range fresh {
		if err := l.sign(ctx, &fresh[index]); err != nil {
			return err
		}
	}
	if len(fresh) > 0 {
		if err := l.Shelf.Adopt(ctx, fresh); err != nil {
			return err
		}
	}
	_, err = l.InForce(ctx)
	return err
}

// missing returns the rules of the product that are not in force yet, without a signature.
func (l *Library) missing(active []Document) ([]Document, error) {
	known := map[string]*Rule{}
	for _, rule := range l.Product {
		known[rule.ID] = rule
	}
	for _, each := range active {
		if each.Area != "" {
			continue
		}
		rule, found := known[each.ID]
		if !found || rule.Version < each.Version || rule.Version == each.Version && rule.Hash != each.Hash {
			return nil, fmt.Errorf("%w: %s@%d with %s", ErrOtherRules, each.ID, each.Version, each.Hash)
		}
		if rule.Version == each.Version {
			delete(known, each.ID)
		}
	}
	var fresh []Document
	for _, rule := range l.Product {
		if known[rule.ID] != nil {
			fresh = append(fresh, Document{
				Content: rule.Content, Version: rule.Version, Hash: rule.Hash, State: Active, Changed: l.Now(),
			})
		}
	}
	return fresh, nil
}

// sign gives a document its signature.
func (l *Library) sign(ctx context.Context, document *Document) error {
	statement, err := document.Statement()
	if err != nil {
		return err
	}
	signed, err := jose.SignSet(ctx, l.Signer, statement)
	if err != nil {
		return fmt.Errorf("sign %s@%d: %w", document.ID, document.Version, err)
	}
	document.Signature = signed.Detach()
	return nil
}

// InForce returns the documents in force of every area, for a component that evaluates them itself.
func (l *Library) InForce(ctx context.Context) ([]Document, error) {
	return l.proven(ctx, l.Shelf.Active)
}

// MayRead returns nil when K03 lets the person behind the call read the rules of an area, and ErrNotAllowed when
// it does not.
func (l *Library) MayRead(ctx context.Context, area wire.Area) error {
	decided, err := l.Rights.Decide(ctx, decision.Question{
		Action: "rule.read", Resource: decision.Resource{
			Type: "RuleSet", ID: string(area), Attributes: map[string]any{"area": area},
		},
	})
	if err == nil && !decided.Allowed() {
		return ErrNotAllowed
	}
	return err
}

// Read returns every version of the documents of an area and of the product, for the person behind the call.
func (l *Library) Read(ctx context.Context, area wire.Area) ([]Document, error) {
	if err := l.MayRead(ctx, area); err != nil {
		return nil, err
	}
	return l.proven(ctx, func(ctx context.Context) ([]Document, error) { return l.Shelf.Of(ctx, area) })
}

// Version returns one version of a document of an area or of the product, for the person behind the call.
func (l *Library) Version(ctx context.Context, area wire.Area, id string, version int) (Document, error) {
	found, err := l.Read(ctx, area)
	if err != nil {
		return Document{}, err
	}
	at := slices.IndexFunc(found, func(each Document) bool { return each.ID == id && each.Version == version })
	if at < 0 {
		return Document{}, ErrNoDocument
	}
	return found[at], nil
}

// proven returns documents when the evidence chain has an entry about each of them, because without it no
// version is in force (I-03). It returns all or none: whoever gets a part cannot see that a rule is missing.
func (l *Library) proven(
	ctx context.Context, find func(ctx context.Context) ([]Document, error),
) ([]Document, error) {
	found, err := find(ctx)
	if err != nil || allProven(found) {
		return found, err
	}
	if err := l.Shelf.Prove(ctx); err != nil {
		return nil, err
	}
	if found, err = find(ctx); err != nil {
		return nil, err
	}
	if !allProven(found) {
		return nil, errors.New("a rule in force has no entry in the evidence chain")
	}
	return found, nil
}

// allProven reports whether every document has its entry.
func allProven(documents []Document) bool {
	return !slices.ContainsFunc(documents, func(each Document) bool { return each.Evidence == (wire.EvidenceRef{}) })
}
