// Refusals: why a definition is not registered (K07 LLD 6).

package library

// Reason is the <class>.<reason> of an error in the catalogue of K07.
type Reason string

// The reasons. What is wrong with a definition itself is a list of definition.Problems.
const (
	InvalidRequest    Reason = "invalid.request"
	InvalidDefinition Reason = "invalid.definition"
	NotRegistered     Reason = "conflict.registered"
	KeyReused         Reason = "conflict.idempotency"
)

// Refusal is the answer to a request that the rules do not allow. The detail is for the caller.
type Refusal struct {
	Reason Reason
	Detail string
}

// Error implements error.
func (r *Refusal) Error() string { return r.Detail }

// Refuse returns a refusal.
func Refuse(reason Reason, detail string) error {
	return &Refusal{Reason: reason, Detail: detail}
}
