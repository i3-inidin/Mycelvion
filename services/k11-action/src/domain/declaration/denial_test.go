package declaration_test

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// denial is a change of the world or the wish that leads to a denial.
type denial struct {
	change func(w *world, wish *declaration.Wish)
	step   declaration.Step
	reason declaration.Reason
}

func TestADeclarationThatIsNotValidIsDenied(t *testing.T) {
	isDenied(t, map[string]denial{
		"an action that does not exist": {
			func(_ *world, wish *declaration.Wish) { wish.Action = "mail.forward" },
			declaration.StepValidation, declaration.UnknownAction,
		},
		"a purpose that does not exist": {
			func(_ *world, wish *declaration.Wish) { wish.Call.Purpose = "office.fun" },
			declaration.StepValidation, declaration.UnknownPurpose,
		},
		"a data class that does not exist": {
			func(_ *world, wish *declaration.Wish) { wish.DataClass = "whatever" },
			declaration.StepValidation, declaration.UnknownDataClass,
		},
		"a target nobody has connected": {
			func(_ *world, wish *declaration.Wish) { aim(wish, "smtp:mailbox/other") },
			declaration.StepValidation, declaration.UnknownTarget,
		},
		"a target whose data class does not exist": {
			func(_ *world, wish *declaration.Wish) { aim(wish, invoices) },
			declaration.StepValidation, declaration.UnknownDataClass,
		},
		"another tool than that of the target": {
			func(_ *world, wish *declaration.Wish) { wish.Tool = "mail-relay@1.4.0" },
			declaration.StepValidation, declaration.ToolNotOfTarget,
		},
		"a tool that is not admitted": {
			func(w *world, _ *declaration.Wish) { w.admission = installation.Admission{} },
			declaration.StepValidation, declaration.ToolNotAdmitted,
		},
		"an action the admission does not have": {
			func(w *world, _ *declaration.Wish) { w.admission.ActionTypes = []string{"calendar.write"} },
			declaration.StepValidation, declaration.ActionNotAdmitted,
		},
		"an action the tool does not have": {
			func(w *world, _ *declaration.Wish) { w.admission.Manifest.ActionTypes = nil },
			declaration.StepValidation, declaration.ActionNotAdmitted,
		},
		"a tool that nobody may use alone": {
			func(w *world, _ *declaration.Wish) { w.admission.Autonomy = installation.Assist },
			declaration.StepValidation, declaration.AutonomyTooHigh,
		},
		"a guardian that nobody has connected": {
			func(w *world, _ *declaration.Wish) { w.admission.Manifest.Guarded = true },
			declaration.StepValidation, declaration.GuardianUnknown,
		},
	})
}

func TestTheFirstNoEndsTheDecision(t *testing.T) {
	isDenied(t, map[string]denial{
		"K03": {func(w *world, _ *declaration.Wish) { w.allowed = false }, declaration.StepAccess, ""},
		"K16": {func(w *world, _ *declaration.Wish) { w.fits = false }, declaration.StepLimits, ""},
		"a rule": {
			func(_ *world, wish *declaration.Wish) {
				wish.Parameters = []byte(strings.ReplaceAll(toBen, "example.org", "example.com"))
			}, declaration.StepRules, "",
		},
		"K03, when K19 asks it again": {
			func(w *world, _ *declaration.Wish) { w.failures["k19"] = declaration.ErrDenied },
			declaration.StepAccess, "",
		},
	})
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
			if decided.Step != each.step || decided.Reason != each.reason {
				t.Errorf("denied at %s for %q", decided.Step, decided.Reason)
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
