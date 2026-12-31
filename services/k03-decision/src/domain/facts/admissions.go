// What K04 has admitted (K03 LLD 3.1, step 5).

package facts

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// MaxAdmissionAge is how long an admission is used at most, counted from the question to K04. K04 can
// allow less.
const MaxAdmissionAge = time.Minute

// Registered names something in the registry, and the area that wants to use it.
type Registered struct {
	// Kind and Subject are those of K04, e.g. model and the ID of the model in the catalogue of K10.
	Kind    string
	Subject string
	Area    wire.Area
}

// Admission is what K04 says about something. Its zero value admits nothing.
type Admission struct {
	// Admitted is also false for what K04 does not know.
	Admitted bool
	// DataClasses are the classes of content for which something is admitted. No other is.
	DataClasses []string

	// The rest is about agents. Manifest is the hash of the manifest that is admitted.
	Manifest  wire.Hash
	RiskClass string
	// Models and ActionTypes are all that the agent may use.
	Models, ActionTypes []string
	// Ceiling is the highest autonomy; empty if the admission does not limit it.
	Ceiling string
}

// Covers reports whether something is admitted for content of a class.
func (a Admission) Covers(dataClass string) bool {
	return a.Admitted && slices.Contains(a.DataClasses, dataClass)
}

// Registry asks K04 about something. It also returns how long the answer may be used.
type Registry func(ctx context.Context, about Registered) (Admission, time.Duration, error)

// Admissions is a Registry with a memory.
type Admissions struct {
	memory *memory[Registered, Admission]
}

// NewAdmissions returns an empty memory above the registry.
func NewAdmissions(registry Registry) *Admissions {
	return &Admissions{newMemory(MaxAdmissionAge, registry)}
}

// Of returns the admission of each thing. When K04 cannot answer about one of them, that is an error.
func (a *Admissions) Of(ctx context.Context, things ...Registered) (map[Registered]Admission, error) {
	found, _, err := a.memory.about(ctx, things)
	return found, err
}

// Forget drops what is known about something, because K04 has said that its admission changed.
func (a *Admissions) Forget(about Registered) {
	a.memory.forget(about)
}

// ForgetAll drops everything.
func (a *Admissions) ForgetAll() {
	a.memory.forgetAll()
}
