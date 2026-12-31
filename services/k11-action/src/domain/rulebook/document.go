// Package rulebook says what the rules of an area say about an action (K11 LLD 3.2). Each rule is a
// signed document with a module in Rego. Its author writes when the rule speaks; what follows from it
// is decided here, so nobody can weaken the rule of somebody else.
package rulebook

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Tier says how firm a rule is.
type Tier string

// The tiers. The baseline comes with the product, and nothing relaxes it.
const (
	TierBaseline  Tier = "baseline"
	TierDefault   Tier = "default"
	TierException Tier = "exception"
)

// Type says what a rule decides and how much of an action it sees.
type Type string

// The types of rules.
const (
	Prohibition Type = "prohibition"
	Condition   Type = "condition"
	Referral    Type = "referral"
	Exception   Type = "exception"
)

// answers are the rules of Rego that a module of each type defines.
var answers = map[Type]string{Prohibition: "deny", Condition: "deny", Referral: "refer", Exception: "relax"}

// Content is what somebody proposes; it never changes afterwards. The names of the members are those of
// RuleContent in k11.rulebook.v1.
type Content struct {
	ID string `json:"id"`
	// Area is the only one in which the rule applies; a shipped rule has none and applies everywhere.
	Area wire.Area `json:"area,omitzero"`
	// BasedOn is the version this one replaces, zero for the first one.
	BasedOn     int      `json:"based_on,omitzero"`
	Tier        Tier     `json:"tier"`
	Type        Type     `json:"type"`
	Title       string   `json:"title"`
	ReasonCode  string   `json:"reason_code"`
	Owner       string   `json:"owner"`
	Source      string   `json:"source,omitzero"`
	ActionTypes []string `json:"action_types"`
	DataClasses []string `json:"data_classes,omitempty"`
	// Relaxes names the rule an exception is about.
	Relaxes string `json:"relaxes,omitzero"`
	// ApprovalMinutes is how long a confirmation of a referral can be used, zero for the default.
	ApprovalMinutes int    `json:"approval_minutes,omitzero"`
	Rego            string `json:"rego"`
	Tests           []Test `json:"tests,omitempty"`
}

// Test is a case, and whether the rule speaks in it.
type Test struct {
	Name     string         `json:"name"`
	Expected bool           `json:"expected"`
	Input    jsontext.Value `json:"input"`
}

// Hash names a content. Its tests do not belong to it, because whoever evaluates the rule does not get
// them.
func (c Content) Hash() (wire.Hash, error) {
	c.Tests = nil
	text, err := wire.Canonical(c)
	if err != nil {
		return "", fmt.Errorf("content of %s: %w", c.ID, err)
	}
	return wire.SHA256(text), nil
}

// Rule is a version of a document that has passed its checks and can be asked.
type Rule struct {
	Content
	Version int
	Hash    wire.Hash

	module *module
}

// Compile turns a version of a document into a rule. It returns Flaws when the content cannot be one.
func Compile(content Content, version int) (*Rule, error) {
	hash, err := content.Hash()
	if err != nil {
		return nil, err
	}
	flaws := content.flaws()
	compiled, err := compileModule(content.Type, content.Rego)
	if err != nil {
		flaws = append(flaws, explain(err)...)
	}
	if len(flaws) > 0 {
		return nil, flaws
	}
	return &Rule{Content: content, Version: version, Hash: hash, module: compiled}, nil
}

// Name is the rule as decisions and evidence name it.
func (r *Rule) Name() string {
	return fmt.Sprintf("%s@%d", r.ID, r.Version)
}

// concerns reports whether the rule is asked about an action of this type with data of this class.
func (r *Rule) concerns(action, dataClass string) bool {
	return r.concernsType(action) && (len(r.DataClasses) == 0 || slices.Contains(r.DataClasses, dataClass))
}

// concernsType reports whether the rule is about actions of this type, at least with data of some class.
func (r *Rule) concernsType(action string) bool {
	return slices.Contains(r.ActionTypes, action) || slices.Contains(r.ActionTypes, "*")
}

// flaws returns what the contract cannot say about the members of a content among each other.
func (c Content) flaws() Flaws {
	first, _, _ := strings.Cut(c.ID, ".")
	shipped := first == string(TierBaseline) || first == string(TierDefault)
	var found Flaws
	for _, each := range []struct {
		wrong bool
		text  string
	}{
		{shipped && c.Area != "", "the names that begin with " + first + ". belong to the shipped rules"},
		{shipped && first != string(c.Tier), "a rule named " + first + " belongs to the tier " + first},
		{!shipped && c.Area == "", "a rule without an area is a shipped one"},
		{!shipped && c.Tier == TierBaseline, "the tier baseline has only shipped rules"},
		{(c.Tier == TierException) != (c.Type == Exception), "tier and type exception belong together"},
		{(c.Type == Exception) != (c.Relaxes != ""), "relaxes belongs to an exception, and only there"},
		{c.Type != Referral && c.ApprovalMinutes != 0, "approval_minutes is only for a referral"},
		{c.Type == Prohibition && len(c.DataClasses) > 0, "a prohibition has no data_classes"},
	} {
		if each.wrong {
			found = append(found, each.text)
		}
	}
	return found
}
