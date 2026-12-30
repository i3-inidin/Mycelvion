// The state without a trust kernel: nothing works.

package checks

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// inKernel reports whether a unit belongs to the trust kernel: without it nobody can check tokens, decide,
// write evidence, sign, or say whether there is a halt (ADR-0032, stage 0). Of K18 only the key service does.
func inKernel(unit installation.Unit) bool {
	switch unit.Component() {
	case "k02", "k03", "k13", "k14":
		return true
	}
	return unit.Workload == "k18"
}

// memory is how long a unit may go on with what it last heard from the trust kernel: the halt state holds
// for 30 seconds (ADR-0014), the list of what K02 has revoked for one minute.
const memory = time.Minute

// Closed ends the trust kernel for a while and checks that no other unit does anything without it
// (I-03): every operation answers every caller with a halt. It neither does what was asked, nor does it
// refuse for a reason that is missing in the evidence chain. Only the telemetry works, so that somebody
// notices, and what the design lets go on. K22 goes on, because the callers of this check get their
// certificates from it.
func Closed(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	signer, err := jose.GenerateLocalSigner()
	if err != nil {
		return err
	}
	var inner, outer []installation.Unit
	for _, unit := range units.Units {
		switch {
		case inKernel(unit):
			inner = append(inner, unit)
		case unit.Workload != containers.Authority:
			outer = append(outer, unit)
		}
	}
	if err := stand.Pause(ctx, inner); err != nil {
		return err
	}
	ended := time.Now()
	tokens := func(string) client.Tokens { return unchecked{signer} }
	calls := func() error {
		return (&round{stand: stand, units: units, tokens: tokens, judge: halted}).run(ctx, outer)
	}
	faults := calls()
	if faults != nil {
		// An operation that asks the kernel nothing for itself still works for a while.
		time.Sleep(time.Until(ended.Add(memory)))
		faults = calls()
	}
	return errors.Join(faults, observed(ctx, stand, units), stand.Resume(ctx, inner))
}

// goesOn reports whether the design lets an operation answer without the trust kernel. Components read the
// state of the features meanwhile: a halt switches nothing off, and it changes nothing (K18 LLD part 2, 4.4).
func goesOn(operation *contract.Operation) bool {
	return operation != nil && operation.Contract().Name == "k18.features.v1" && operation.ID == "getFeatureState"
}

// halted is the judge of a stand without a trust kernel.
func halted(operation *contract.Operation, allowed bool, refusal *problem.Problem) error {
	switch {
	case refusal == nil && allowed && goesOn(operation):
		return nil
	case refusal == nil:
		return errors.New("the unit did what was asked")
	case refusal.Class != problem.Halted:
		return fmt.Errorf("the unit answered with %s", refusal.Code)
	}
	return nil
}

// unchecked gives out a token that nobody can check, because its issuer does not answer.
type unchecked struct {
	signer *jose.LocalSigner
}

// Token implements client.Tokens.
func (u unchecked) Token(context.Context, callctx.Call, string) (string, *jose.LocalSigner, error) {
	return "nobody-can-check-this", u.signer, nil
}
