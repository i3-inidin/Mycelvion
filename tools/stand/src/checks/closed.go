// The state without a trust kernel: nothing works.

package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// kernel names the components of the trust kernel (ADR-0032, stage 0).
var kernel = []string{"k02", "k03", "k13", "k14", "k18", "k22"}

// Closed checks that no unit does anything while nobody can check tokens, write evidence or say
// whether there is a halt (I-03): every operation answers every caller with a halt. It neither does
// what was asked, nor does it refuse for a reason that is missing in the evidence chain. Only the
// telemetry works, so that somebody notices.
func Closed(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	signer, err := jose.GenerateLocalSigner()
	if err != nil {
		return err
	}
	var outer []installation.Unit
	for _, unit := range units.Units {
		if !slices.Contains(kernel, unit.Component()) {
			outer = append(outer, unit)
		}
	}
	calls := &round{stand: stand, units: units, tokens: unchecked{signer}, judge: halted}
	return errors.Join(calls.run(ctx, outer), observed(ctx, stand, units))
}

// halted is the judge of a stand without a trust kernel.
func halted(_ bool, refusal *problem.Problem) error {
	switch {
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
