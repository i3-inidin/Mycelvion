// Expressions of the steps, and what a task shows (K07 LLD 2.1 and 3.1).

package definition

import "github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"

// Expression is what a step says in the expression language. It can be evaluated when the definition has
// passed its checks.
type Expression struct {
	written string
	*expressions.Expression
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (e *Expression) UnmarshalText(text []byte) error {
	e.written = string(text)
	return nil
}

// Given reports whether the step has this expression.
func (e *Expression) Given() bool { return e.written != "" }

// compile makes an expression ready for use.
func (e *Expression) compile(scope *expressions.Scope, wanted expressions.Result, place string, found *Problems) {
	if !e.Given() {
		return
	}
	compiled, err := scope.Compile(e.written, wanted)
	if err != nil {
		found.add(place, err.Error())
		return
	}
	e.Expression = compiled
}

// checkExpressions compiles every expression with what its step can read.
func (d *Definition) checkExpressions(found *Problems) {
	for index, before := range d.past() {
		step, scope := d.Steps[index], d.scope(before)
		switch step.Kind {
		case AgentStep:
			step.Input.compile(scope.ForAgent(), expressions.Words, step.place+"/input", found)
		case ActionStep:
			step.Params.compile(scope, expressions.Parameters, step.place+"/params", found)
		case ConditionStep:
			step.When.compile(scope, expressions.Condition, step.place+"/when", found)
		case WaitStep:
			step.Filter.compile(scope.WithEvent(), expressions.Condition, step.place+"/filter", found)
		case TaskStep:
			d.checkTask(step, before, found)
			d.checkPreview(step, scope, found)
		}
		for _, name := range names(step.Values) {
			step.Values[name].compile(scope, expressions.Single, step.place+"/values/"+name, found)
		}
	}
}

// checkTask checks that a person sees for a task what is there, and all that their decision binds.
func (d *Definition) checkTask(step *Step, before past, found *Problems) {
	shown := map[string]bool{"definition": true, "preview": step.Preview != ""}
	for _, name := range step.Shows {
		if name == expressions.Inputs {
			shown["inputs"] = true
			continue
		}
		shown["outputs"] = true
		if !before.sometimes[name] || d.results(name).Members[output] == (expressions.Member{}) {
			found.add(step.place+"/shows", name+" is no earlier step with an output")
		}
	}
	if step.Decision == nil {
		return
	}
	for _, part := range step.Decision.BindsTo {
		if !shown[part] {
			found.add(step.place+"/decision/binds_to", "the person does not see the "+part)
		}
	}
	if step.Decision.FourEyes && step.Assignee.RunPerson {
		found.add(step.place+"/decision/four_eyes", "nobody can decide: the task is for the person of the run")
	}
}

// checkPreview checks that a task can show the parameters of a later action: they are there before
// somebody decides, and so the action has them exactly as they were shown.
func (d *Definition) checkPreview(step *Step, scope *expressions.Scope, found *Problems) {
	if step.Preview == "" {
		return
	}
	action, there := d.Step(step.Preview)
	if !there || action.Kind != ActionStep || !d.leads(step.ID, action.ID) {
		found.add(step.place+"/preview", step.Preview+" is no later action")
		return
	}
	early := Expression{written: action.Params.written}
	early.compile(scope, expressions.Parameters, step.place+"/preview", found)
}
