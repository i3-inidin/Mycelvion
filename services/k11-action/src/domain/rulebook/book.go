// How the rules in force become one decision (K11 LLD 3.2). The order is fixed here and not by authors:
// what the baseline denies stays denied, an exception relaxes only the one rule it names, a referral
// waits for a person, and a rule without an answer denies.

package rulebook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Result is what the rulebook says about an action.
type Result string

// The results.
const (
	Allow Result = "allow"
	Deny  Result = "deny"
	Refer Result = "refer"
)

// Verdict is a result and what has led to it.
type Verdict struct {
	Result Result
	// Rules names every rule that has spoken, also those that were relaxed or that a person confirmed.
	Rules []string
	// Deciding are the rules the result rests on; none for Allow.
	Deciding []*Rule
	// Failures are the rules without an answer. They deny, and somebody has to look at them.
	Failures []Failure
	// Open are the members of Input.Missing that a rule wanted to see. With them the result can be another
	// one, unless it is Deny.
	Open []Member
}

// Failure is a rule without an answer.
type Failure struct {
	Rule *Rule
	Err  error
}

// Book holds the rules in force in one area, those of the product among them.
type Book struct {
	// Version names the rules. It changes when one of them does.
	Version string

	denying, referring []*Rule
	// relaxing holds the exceptions by the rule they are about.
	relaxing map[string][]*Rule
}

// NewBook puts rules together. There can be only one version of each.
func NewBook(rules []*Rule) (*Book, error) {
	rules = slices.SortedFunc(slices.Values(rules), func(a, b *Rule) int { return cmp.Compare(a.ID, b.ID) })
	book := &Book{relaxing: map[string][]*Rule{}}
	var err error
	if book.Version, err = versionOf(rules); err != nil {
		return nil, err
	}
	for index, rule := range rules {
		if index > 0 && rules[index-1].ID == rule.ID {
			return nil, fmt.Errorf("%s and %s are both in force", rules[index-1].Name(), rule.Name())
		}
		switch rule.Type {
		case Prohibition, Condition:
			book.denying = append(book.denying, rule)
		case Referral:
			book.referring = append(book.referring, rule)
		case Exception:
			book.relaxing[rule.Relaxes] = append(book.relaxing[rule.Relaxes], rule)
		default:
			return nil, fmt.Errorf("%s has an unknown type", rule.Name())
		}
	}
	return book, nil
}

// versionOf returns the first 16 hex digits of the hash over id, version and hash of each rule, sorted
// by id.
func versionOf(rules []*Rule) (string, error) {
	type name struct {
		Hash    wire.Hash `json:"hash"`
		ID      string    `json:"id"`
		Version int       `json:"version"`
	}
	names := make([]name, 0, len(rules))
	for _, rule := range rules {
		names = append(names, name{Hash: rule.Hash, ID: rule.ID, Version: rule.Version})
	}
	text, err := wire.Canonical(names)
	if err != nil {
		return "", err
	}
	digest, err := wire.SHA256(text).Bytes()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest[:8]), nil
}

// Decide asks the rules about an action. confirmed names the referrals a person has confirmed for exactly
// this action (LLD 3.4). One confirmation has to cover every rule that asks for a person: when one is
// missing, all of them ask again. An error means that there is no verdict, for example because nobody
// waits for it any more; it is never an Allow.
//
// A rule that looks at something missing is not asked, whatever it would say. So Deny holds for every value of
// what is missing, and every other result only as far as Verdict.Open allows.
func (b *Book) Decide(ctx context.Context, input Input, confirmed []string) (Verdict, error) {
	action, err := term(input.Action)
	if err != nil {
		return Verdict{}, err
	}
	all, err := term(input)
	if err != nil {
		return Verdict{}, err
	}
	h := &hearing{book: b, kind: input.Type, class: input.DataClass, action: action, all: all, missing: input.Missing}
	h.anyClass = slices.Contains(input.Missing, MemberDataClass)
	denying, err := h.standing(ctx, b.denying)
	if err != nil {
		return Verdict{}, err
	}
	if len(denying) > 0 || len(h.failures) > 0 {
		return h.verdict(Deny, denying), nil
	}
	referring, err := h.standing(ctx, b.referring)
	if err != nil {
		return Verdict{}, err
	}
	missing := func(rule *Rule) bool { return !slices.Contains(confirmed, rule.Name()) }
	switch {
	case len(h.failures) > 0:
		return h.verdict(Deny, nil), nil
	case slices.ContainsFunc(referring, missing):
		return h.verdict(Refer, referring), nil
	}
	return h.verdict(Allow, nil), nil
}

// Prohibits asks only the prohibitions about an action, with the facts of the content that is about to
// leave. The executor does it right before the target, and the guardian once more behind it.
func (b *Book) Prohibits(ctx context.Context, action Action) (Verdict, error) {
	seen, err := term(action)
	if err != nil {
		return Verdict{}, err
	}
	h := &hearing{book: b, kind: action.Type, action: seen}
	denying, err := h.standing(ctx, slices.DeleteFunc(slices.Clone(b.denying), func(rule *Rule) bool {
		return rule.Type != Prohibition
	}))
	switch {
	case err != nil:
		return Verdict{}, err
	case len(denying) > 0 || len(h.failures) > 0:
		return h.verdict(Deny, denying), nil
	}
	return h.verdict(Allow, nil), nil
}

// hearing is one action before the rules.
type hearing struct {
	book        *Book
	kind, class string
	// action is what prohibitions see, and all what the others do.
	action, all *ast.Term
	missing     []Member
	// anyClass says that the class is missing too, so a rule for some classes may be asked or not.
	anyClass bool

	spoken   []string
	failures []Failure
	open     []Member
}

// standing returns the rules that speak and that no exception relaxes. A rule without an answer is noted
// as a failure.
func (h *hearing) standing(ctx context.Context, rules []*Rule) ([]*Rule, error) {
	var found []*Rule
	for _, rule := range rules {
		if h.isOpen(rule) {
			continue
		}
		spoken, err := h.ask(ctx, rule)
		if err != nil {
			return nil, err
		}
		if !spoken {
			continue
		}
		relaxed, err := h.relaxed(ctx, rule)
		if err != nil {
			return nil, err
		}
		if !relaxed {
			found = append(found, rule)
		}
	}
	return found, nil
}

// relaxed asks the exceptions to a rule. Nothing relaxes the baseline or a prohibition, whatever an
// exception says. An exception that looks at something missing may relax the rule, so the rule does not count.
func (h *hearing) relaxed(ctx context.Context, rule *Rule) (bool, error) {
	if rule.Tier != TierDefault || rule.Type == Prohibition {
		return false, nil
	}
	for _, exception := range h.book.relaxing[rule.ID] {
		if h.isOpen(exception) {
			return true, nil
		}
		if spoken, err := h.ask(ctx, exception); err != nil || spoken {
			return spoken, err
		}
	}
	return false, nil
}

// isOpen reports whether a rule about the action looks at something missing, and notes what it is.
func (h *hearing) isOpen(rule *Rule) bool {
	perhaps := h.anyClass && len(rule.DataClasses) > 0 && rule.concernsType(h.kind)
	if !perhaps && !rule.concerns(h.kind, h.class) {
		return false
	}
	var found bool
	for _, member := range h.missing {
		if slices.Contains(rule.module.reads, member) || perhaps && member == MemberDataClass {
			found = true
			h.open = append(h.open, member)
		}
	}
	return found
}

// ask returns whether a rule speaks. An error means that nobody waits for the answer any more.
func (h *hearing) ask(ctx context.Context, rule *Rule) (bool, error) {
	if !rule.concerns(h.kind, h.class) {
		return false, nil
	}
	seen := h.all
	if rule.Type == Prohibition {
		seen = h.action
	}
	spoken, err := rule.module.speaks(ctx, seen)
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case err != nil:
		h.failures = append(h.failures, Failure{Rule: rule, Err: err})
		return false, nil
	case spoken:
		h.spoken = append(h.spoken, rule.Name())
	}
	return spoken, nil
}

// verdict closes the hearing.
func (h *hearing) verdict(result Result, deciding []*Rule) Verdict {
	slices.Sort(h.spoken)
	slices.Sort(h.open)
	return Verdict{
		Result: result, Rules: h.spoken, Deciding: deciding, Failures: h.failures, Open: slices.Compact(h.open),
	}
}

// TooLate returns an error with the names of the rules that had not enough time, or nil. That can be a matter of
// the load, so for an action that is not declared yet it says nothing.
func (v Verdict) TooLate() error {
	var slow []string
	for _, each := range v.Failures {
		if errors.Is(each.Err, ErrTooLong) {
			slow = append(slow, each.Rule.Name())
		}
	}
	if slow == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", strings.Join(slow, ", "), ErrTooLong)
}

// Unanswered returns why rules had no answer, or nil when all have answered.
func (v Verdict) Unanswered() error {
	var all []error
	for _, each := range v.Failures {
		all = append(all, fmt.Errorf("%s: %s", each.Rule.Name(), strings.Join(explain(each.Err), "; ")))
	}
	return errors.Join(all...)
}
