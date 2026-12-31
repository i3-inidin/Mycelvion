// What others have cited, and whether it can still be cited (K09 LLD 3.4).

package knowledge

// Standing says whether somebody can still cite an object or a statement. The values are those of the
// contract k09.retrieval.v1.
type Standing string

// The standings.
const (
	// InForce is an object that is there, or a statement that counts. Everything else cannot be cited.
	InForce Standing = "in_force"
	// Ended is a statement that was rejected or replaced, or that has lost a source.
	Ended Standing = "ended"
	// Deleted is an object that was deleted or erased.
	Deleted Standing = "deleted"
	// Unknown is an ID of which nobody knows anything, e.g. after a restore.
	Unknown Standing = "unknown"
)
