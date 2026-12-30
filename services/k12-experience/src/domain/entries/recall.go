// Recalling: which entries apply to a run, in which order, and what could not be looked up (K12 LLD 3.2).

package entries

import "slices"

// Levels of entries that are in a personal store. All others belong to more than one person.
const (
	// UserCustomer is meant for one customer.
	UserCustomer = "user_customer"
	// UserGeneral is always meant.
	UserGeneral = "user_general"
)

// Question asks for what is remembered. It names every level to look at.
type Question struct {
	Levels      []string `json:"levels"`
	CustomerRef string   `json:"customer_ref,omitzero"`
}

// Personal returns the levels of the question that are in the personal store.
func (q Question) Personal() []string {
	return slices.DeleteFunc(slices.Clone(q.Levels), func(level string) bool { return !personal(level) })
}

// Shared returns the levels of the question that are not in the personal store.
func (q Question) Shared() []string {
	return slices.DeleteFunc(slices.Clone(q.Levels), personal)
}

// personal reports whether the entries of a level are in the store of a person.
func personal(level string) bool {
	return level == UserCustomer || level == UserGeneral
}

// Applying returns the entries that apply: those for the customer first, then those that are always
// meant. Within each of them the order stays as it is.
func (q Question) Applying(all []Entry) []Entry {
	applying := []Entry{}
	for _, level := range []string{UserCustomer, UserGeneral} {
		if !slices.Contains(q.Levels, level) {
			continue
		}
		for _, entry := range all {
			if entry.Level == level && (level == UserGeneral || entry.Scope.CustomerRef == q.CustomerRef) {
				applying = append(applying, entry)
			}
		}
	}
	return applying
}

// Recall is the answer to a question. It names every level that could not be looked up, so that an
// empty list never stands for a store that stayed closed.
type Recall struct {
	Completeness string    `json:"completeness"`
	Missing      []Missing `json:"missing,omitzero"`
	Entries      []Entry   `json:"entries"`
}

// Missing is a level that could not be looked up, and the code of the error that says why.
type Missing struct {
	Level string `json:"level"`
	Code  string `json:"code"`
}

// Without notes levels that could not be looked up.
func (r *Recall) Without(levels []string, code string) {
	for _, level := range levels {
		r.Missing = append(r.Missing, Missing{level, code})
	}
}

// Answer says how complete the recall is, now that every level of the question was tried.
func (r *Recall) Answer(question Question) {
	switch len(r.Missing) {
	case 0:
		r.Completeness = "complete"
	case len(question.Levels):
		r.Completeness = "unavailable"
	default:
		r.Completeness = "partial"
	}
}
