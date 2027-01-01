// The checks before anything is used up (K11 LLD 4). They come in a fixed order, and the first one that
// does not pass ends the request: the attempt stays open, and its action token can still be used.

package execution

import (
	"context"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// job is an action on its way through the checks.
type job struct {
	*Executor

	order      Order
	declared   declaration.Declaration
	kind       *actiontype.Type
	parameters actiontype.Parameters
	resource   string
	manifest   installation.Manifest
	way        installation.Way
	execution  Execution
}

// check takes a request through all checks.
func (e *Executor) check(ctx context.Context, order Order) (*job, error) {
	checked := &job{Executor: e, order: order}
	for _, passes := range []func(context.Context) error{
		checked.belongs, checked.hasToken, checked.isTheSame, checked.isAdmitted, checked.isClean,
		checked.isNotHalted, checked.canBeSent, checked.hasReceipt,
	} {
		if err := passes(ctx); err != nil {
			return nil, err
		}
	}
	return checked, nil
}

// belongs finds the declaration. Only who has declared the action can have it carried out, in the same run
// and with the same step token.
func (j *job) belongs(ctx context.Context) error {
	call := j.order.Call
	declared, err := j.Records.Declaration(ctx, j.order.Declaration)
	switch {
	case err != nil:
		return err
	case !declared.Belongs(call.Token):
		return declaration.ErrUnknown
	case call.Token.ID != declared.StepToken:
		return fmt.Errorf("%w: the declaration came with another token", declaration.ErrStep)
	case call.Run != declared.Run || call.Purpose != declared.Purpose:
		return fmt.Errorf("%w: the declaration came in another run or for another purpose", declaration.ErrStep)
	}
	j.declared = declared.At(j.Now())
	if j.declared.State != declaration.Allowed {
		return fmt.Errorf("%w: it is %s", declaration.ErrState, j.declared.State)
	}
	return nil
}

// hasToken compares the action token with the declaration and with who shows it.
func (j *job) hasToken(ctx context.Context) error {
	pass, err := j.Tokens.Read(ctx, j.order.Token)
	if err != nil {
		return err
	}
	if what := pass.differs(j.declared, j.order.Call.Token, j.Now()); what != "" {
		return fmt.Errorf("%w: %s", ErrToken, what)
	}
	return nil
}

// isTheSame brings the parameters into their normal form again: what is sent has to be what was declared.
func (j *job) isTheSame(context.Context) error {
	kind, known := j.Types.Type(j.declared.Action)
	if !known {
		return fmt.Errorf("%w: there is no such action any more", declaration.ErrDenied)
	}
	normal, err := kind.Normalise(j.order.Parameters, j.declared.Target)
	if err != nil {
		// The reason is about parameters that nobody has declared, so it is no answer to anybody.
		return fmt.Errorf("%w: these parameters do not even fit the action: %v", ErrToken, err)
	}
	if normal.Hash() != j.declared.Params {
		return fmt.Errorf("%w: other parameters were declared", ErrToken)
	}
	j.kind, j.parameters = kind, normal
	return nil
}

// isAdmitted looks at the tool and its target again.
func (j *job) isAdmitted(ctx context.Context) error {
	id, version, _ := strings.Cut(j.declared.Tool, "@")
	target, known := j.Installation.Target(j.declared.Target)
	tool, connected := j.Installation.Tool(id)
	if !known || !connected || target.Tool != id {
		return fmt.Errorf("%w: its target or its tool is not connected any more", declaration.ErrDenied)
	}
	admission, err := j.Tools.Admission(ctx, id, version, j.declared.Area)
	if err != nil {
		return err
	}
	acting := declaration.ActorOf(j.order.Call.Token)
	if why := declaration.Unusable(admission, tool, target, j.declared.Action, acting); why != "" {
		return fmt.Errorf("%w: %s", declaration.ErrDenied, why)
	}
	j.manifest, j.resource = admission.Manifest, target.Resource
	j.way = installation.WayTo(tool, version, admission.Manifest)
	return nil
}

// isClean asks the prohibitions about what is about to leave. It is what was declared, but the rules can be
// others by now.
func (j *job) isClean(ctx context.Context) error {
	book, err := j.Books.InForce(ctx, j.declared.Area)
	if err != nil {
		return err
	}
	facts := j.Detector.Facts(detect.Content{Recipients: j.parameters.Recipients(), Texts: j.parameters.Texts()})
	verdict, err := book.Prohibits(ctx, rulebook.Action{
		Type: j.declared.Action, Mode: j.kind.Mode, Target: j.declared.Target,
		Parameters: j.parameters.JSON(), Facts: facts,
	})
	if err != nil {
		return err
	}
	if err := verdict.Unanswered(); err != nil {
		j.Log.ErrorContext(ctx, "rules without an answer forbid an action", "run", j.declared.Run, "error", err)
	}
	if verdict.Result != rulebook.Allow {
		return j.recant(ctx, book.Version, verdict, facts)
	}
	j.execution.Rulebook = book.Version
	return nil
}

// isNotHalted asks for halts of everything the action uses. It is asked again after the action token was
// used up, because a halt counts until the last moment.
func (j *job) isNotHalted(context.Context) error {
	id, _, _ := strings.Cut(j.declared.Tool, "@")
	halted := j.Halts.CheckUse(j.order.Call,
		halt.Use{Scope: halt.ActionType, Target: j.declared.Action}, halt.Use{Scope: halt.Tool, Target: id},
		halt.Use{Scope: halt.Token, Target: string(j.declared.Token.ID)})
	if halted != nil {
		return halted
	}
	return nil
}

// canBeSent asks the adapter, so that a tool that is down, or that has no way for this action, costs nobody a
// step.
func (j *job) canBeSent(ctx context.Context) error {
	return j.Adapters.Check(ctx, j.planned())
}

// hasReceipt completes the execution. Its receipt is signed now: when K18 does not answer, the token is not
// used up yet.
func (j *job) hasReceipt(ctx context.Context) error {
	sent, err := j.parameters.ContentHash(nil)
	if err != nil {
		return err
	}
	now := j.Now()
	begun := &j.execution
	begun.ID, begun.Declared, begun.State = wire.NewID(), j.declared, Sending
	begun.Caller, begun.Key, begun.Content = declaration.Requester(j.order.Call), j.order.Key, j.order.Content
	begun.Started, begun.Until = now, now.Add(lasting)
	begun.Guarantee, begun.Sent, begun.Guardian = j.manifest.Outcome.Guarantee, sent, j.way.Guardian
	if begun.Guarantee == installation.Unverifiable {
		begun.Parameters = j.parameters.JSON()
	}
	begun.Receipt, err = j.Receipts.Sign(ctx, *begun)
	return err
}
