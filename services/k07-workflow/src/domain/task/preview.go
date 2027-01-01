// The preview of an action that comes later, as K11 answers about it in a dry run (K11 LLD 3.6).

package task

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// Verdict is what K11 would decide.
type Verdict string

// The verdicts. After Refer K11 also asks a person when the action is declared.
const (
	Allow Verdict = "allow"
	Refer Verdict = "refer"
	Deny  Verdict = "deny"
)

// Gap names something that K11 could not look at in a dry run, although it counts.
type Gap string

// The gaps: how far the agent goes alone, what K03 decides, the time of the declaration, and the data
// class.
const (
	Autonomy  Gap = "autonomy"
	Access    Gap = "access"
	Time      Gap = "time"
	DataClass Gap = "data_class"
)

// isKnown reports whether K01 has words for it.
func (g Gap) isKnown() bool {
	return g == Autonomy || g == Access || g == Time || g == DataClass
}

// Answer is what K11 says about an action (DryRunResult in its contract).
type Answer struct {
	Result Verdict `json:"result"`
	// Complete says that K11 has asked its rules. The rest is there only then.
	Complete   bool           `json:"complete"`
	Parameters jsontext.Value `json:"parameters"`
	Hash       wire.Hash      `json:"params_hash"`
	// Unchecked names what K11 could not look at.
	Unchecked []Gap `json:"unchecked"`
	// Denial is there after Deny. K11 denies only what it would deny whatever Unchecked turns out to be.
	Denial
}

// Denial says why K11 does not allow an action: the step of its decision that ended it, the reason that this
// step gives, and the rules that had a say (Refusal in the contract). It is only for whoever administers the
// workflow (K07 LLD 6.1).
type Denial struct {
	Step   string   `json:"step"`
	Reason string   `json:"reason,omitzero"`
	Rules  []string `json:"rules,omitzero"`
}

// Denied is the error about an action that K11 does not allow. Its text is for everybody and does not say why.
type Denied struct{ Denial }

// Error implements error.
func (d *Denied) Error() string { return d.Unwrap().Error() }

// Unwrap returns the refusal with which the run ends.
func (d *Denied) Unwrap() error {
	return refusal.New(refusal.ActionDenied, "the action that is to be decided about is not allowed")
}

// Preview is what a person sees of the action (ActionPreview in the contract). The later step declares exactly
// this.
type Preview struct {
	Result     Verdict `json:"result"`
	ActionType string  `json:"action_type"`
	// Tool is the name with the version that K04 had admitted when K11 was asked.
	Tool   string `json:"tool"`
	Target string `json:"target"`
	// Parameters are in the normal form that K11 has returned, not as K07 has worked them out.
	Parameters jsontext.Value `json:"parameters"`
	// Hash is that of the parameters, from the same answer. K07 never works it out itself.
	Hash wire.Hash `json:"params_hash"`
	// Unchecked is what K11 could not look at. It is never nil, so the page always gets an answer. As long as
	// it names something, the action can still be denied for it or referred to a person, and whoever decides
	// has to know that.
	Unchecked []Gap `json:"unchecked"`
}

// Previewed returns the preview of an action with the version of its tool about which K11 was asked. When K11
// denies the action, there is nothing to decide about, so nobody gets a task; the error is then Denied. What
// K11 could not check is no denial: the preview says so, and a name that nobody could explain is a fault. K07
// always gives the parameters, so an answer that is not complete is a fault and no preview.
func Previewed(planned definition.Planned, version string, said Answer) (*Preview, error) {
	if said.Result == Deny {
		return nil, &Denied{said.Denial}
	}
	preview := &Preview{
		Result: said.Result, ActionType: planned.ActionType, Tool: planned.Tool + "@" + version,
		Target: planned.Target, Parameters: said.Parameters, Hash: said.Hash,
		Unchecked: append([]Gap{}, said.Unchecked...),
	}
	known := said.Result == Allow || said.Result == Refer
	for _, gap := range said.Unchecked {
		known = known && gap.isKnown()
	}
	if !known || !said.Complete || !preview.isWhole() {
		return nil, fmt.Errorf("K11 has not said everything about %s with %s", preview.ActionType, preview.Tool)
	}
	return preview, nil
}

// isWhole reports whether everything is there that a decision binds, for one version of the tool.
func (p *Preview) isWhole() bool {
	if p == nil {
		return false
	}
	_, version, _ := strings.Cut(p.Tool, "@")
	return version != "" && len(p.Parameters) > 0 && p.Hash != ""
}
