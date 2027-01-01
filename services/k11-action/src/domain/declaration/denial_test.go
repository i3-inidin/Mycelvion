package declaration_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// denial is a change of the world or the wish that leads to a denial.
type denial struct {
	change func(w *world, wish *declaration.Wish)
	step   declaration.Step
	reason declaration.Reason
	// rules are those that said no.
	rules []string
}

func TestADeclarationThatIsNotValidIsDenied(t *testing.T) {
	isDenied(t, map[string]denial{
		"an action that does not exist": {
			func(_ *world, wish *declaration.Wish) { wish.Action = "mail.forward" },
			declaration.StepValidation, declaration.UnknownAction, nil,
		},
		"a purpose that does not exist": {
			func(_ *world, wish *declaration.Wish) { wish.Call.Purpose = "office.fun" },
			declaration.StepValidation, declaration.UnknownPurpose, nil,
		},
		"a data class that does not exist": {
			func(_ *world, wish *declaration.Wish) { wish.DataClass = "whatever" },
			declaration.StepValidation, declaration.UnknownDataClass, nil,
		},
		"a target nobody has connected": {
			func(_ *world, wish *declaration.Wish) { aim(wish, "smtp:mailbox/other") },
			declaration.StepValidation, declaration.UnknownTarget, nil,
		},
		"a target whose data class does not exist": {
			func(_ *world, wish *declaration.Wish) { aim(wish, invoices) },
			declaration.StepValidation, declaration.UnknownDataClass, nil,
		},
		"another tool than that of the target": {
			func(_ *world, wish *declaration.Wish) { wish.Tool = "mail-relay@1.4.0" },
			declaration.StepValidation, declaration.ToolNotOfTarget, nil,
		},
		"a tool that is not admitted": {
			func(w *world, _ *declaration.Wish) { w.admission = installation.Admission{} },
			declaration.StepValidation, declaration.ToolNotAdmitted, nil,
		},
		"an action the admission does not have": {
			func(w *world, _ *declaration.Wish) { w.admission.ActionTypes = []string{"calendar.write"} },
			declaration.StepValidation, declaration.ActionNotAdmitted, nil,
		},
		"an action the tool does not have": {
			func(w *world, _ *declaration.Wish) { w.admission.Manifest.ActionTypes = nil },
			declaration.StepValidation, declaration.ActionNotAdmitted, nil,
		},
		"a tool that nobody may use alone": {
			func(w *world, _ *declaration.Wish) { w.admission.Autonomy = installation.Assist },
			declaration.StepValidation, declaration.AutonomyTooHigh, nil,
		},
		"an agent whose token does not say how far it goes alone": {
			func(_ *world, wish *declaration.Wish) { wish.Call.Token.Autonomy = "" },
			declaration.StepValidation, declaration.AutonomyTooHigh, nil,
		},
		"a guardian that nobody has connected": {
			func(w *world, _ *declaration.Wish) { w.admission.Manifest.Guarded = true },
			declaration.StepValidation, declaration.GuardianUnknown, nil,
		},
		"a ticket whose requester the tool does not learn": {
			func(w *world, wish *declaration.Wish) {
				wish.Action, wish.Parameters = "ticket.create", []byte(ticket)
				w.admission.ActionTypes = []string{"ticket.create"}
				w.admission.Manifest.ActionTypes = w.admission.ActionTypes
			}, declaration.StepValidation, declaration.RequesterUnknown, nil,
		},
		"an own target whose owner the tool does not learn": {
			func(w *world, _ *declaration.Wish) { w.desk.Installation = connect(w.t, false) },
			declaration.StepValidation, declaration.OwnerUnknown, nil,
		},
	})
}

func TestTheFirstNoEndsTheDecision(t *testing.T) {
	isDenied(t, map[string]denial{
		"K03": {
			func(w *world, _ *declaration.Wish) { w.allowed = false },
			declaration.StepAccess, "", []string{"baseline-1"},
		},
		"K16": {
			func(w *world, _ *declaration.Wish) { w.fits = false },
			declaration.StepLimits, "", []string{"mail.per-agent-day"},
		},
		"a rule": {
			func(_ *world, wish *declaration.Wish) {
				wish.Parameters = []byte(strings.ReplaceAll(toBen, "example.org", "example.com"))
			}, declaration.StepRules, "", []string{"default.text.recipient-outside@1"},
		},
		"K03, when K19 asks it again": {
			func(w *world, _ *declaration.Wish) {
				w.failures["k19"] = &declaration.DeniedError{Access: saidToK19, Cause: errors.New("denied")}
			},
			declaration.StepAccess, "", nil,
		},
	})
}

// restsOn checks that a decision names the entries with the last answers of K03 and of K16.
func (w *world) restsOn(decided declaration.Decision) {
	w.t.Helper()
	var access, limits wire.EvidenceRef
	if w.wasAsked("k03") {
		access = saidByK03
	}
	if w.failures["k19"] != nil {
		access = saidToK19
	}
	if w.wasAsked("k16") {
		limits = saidByK16
	}
	if decided.Access != access || decided.Limits != limits {
		w.t.Errorf("rests on the entries %v and %v", decided.Access, decided.Limits)
	}
}

// isDenied checks that every case ends in a denial at its step, and that nothing is left behind.
func isDenied(t *testing.T, cases map[string]denial) {
	t.Helper()
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			w, wish := newWorld(t), mail()
			each.change(w, &wish)
			made, err := w.declare(wish)
			if err != nil {
				t.Fatal(err)
			}
			decided := made.Decision
			if made.State != declaration.Denied || decided.Result != rulebook.Deny || made.Token.ID != "" {
				t.Errorf("state %s, result %s, token %q", made.State, decided.Result, made.Token.ID)
			}
			w.restsOn(decided)
			if decided.Step != each.step || decided.Reason != each.reason {
				t.Errorf("denied at %s for %q", decided.Step, decided.Reason)
			}
			if !slices.Equal(decided.Rules, each.rules) {
				t.Errorf("denied by %q instead of %q", decided.Rules, each.rules)
			}
			if len(w.ended) != 1 || w.wasAsked("k16") && w.fits != w.wasAsked("release") {
				t.Errorf("stored %d times, asked %q", len(w.ended), w.asked)
			}
		})
	}
}

// aim lets a wish and its token name another target.
func aim(wish *declaration.Wish, target string) {
	wish.Target, wish.Call.Token.Step.Target = target, target
}
