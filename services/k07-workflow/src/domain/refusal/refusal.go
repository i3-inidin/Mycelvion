// Package refusal says why K07 does not do what somebody asks for (K07 LLD 6).
package refusal

// Reason is the <class>.<reason> of an error in the catalogue of K07.
type Reason string

// The reasons.
const (
	InvalidRequest    Reason = "invalid.request"
	InvalidDefinition Reason = "invalid.definition"
	// InvalidExpression ends a run: an expression gives no value that its step can use.
	InvalidExpression Reason = "invalid.expression"
	NotRegistered     Reason = "conflict.registered"
	KeyReused         Reason = "conflict.idempotency"
	TaskDone          Reason = "conflict.task_done"
	TaskEnded         Reason = "conflict.task_ended"
	BindingChanged    Reason = "conflict.binding_changed"
	FourEyes          Reason = "forbidden.four_eyes"
	// ActionDenied ends a run: K11 does not allow an action of it.
	ActionDenied Reason = "forbidden.action_denied"
)

// Refusal is the answer to a request that the rules do not allow. The detail is for the caller.
type Refusal struct {
	Reason Reason
	Detail string
}

// Error implements error.
func (r *Refusal) Error() string { return r.Detail }

// New returns a refusal.
func New(reason Reason, detail string) error {
	return &Refusal{Reason: reason, Detail: detail}
}
