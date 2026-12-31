// Package rollout keeps all instances of the unit on the same rules (K03 LLD 5.3). They meet in the
// store: each says which rules it decides with, and learns what it has to load.
package rollout

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

const (
	// Silence is how long the others wait for an instance they do not hear of. After that it is gone.
	Silence = 5 * time.Minute
	// Life is how long a preparation lasts when nobody ends it.
	Life = 30 * time.Second

	// alone is how long an instance decides without meeting the others. It stops before they give it
	// up, because from then on they may change the rules without it.
	alone = Silence - 30*time.Second
	// brief is the same time once it has said that a new version can come: nobody waits for it any more.
	brief = 5 * time.Second
	// beat is the time between two meetings, rush the time while a version is being prepared.
	beat = time.Second
	rush = 100 * time.Millisecond
	// patience is how long an activation waits for all instances.
	patience = 10 * time.Second
	// limit is the time for one look at the store.
	limit = 10 * time.Second
	// patrol is the time after which an instance compares the store with the evidence chain although nobody
	// has changed the rules.
	patrol = time.Minute

	// none is the generation of an instance that does not have the rules of all areas.
	none = -1
)

// Standing is what an instance says about itself.
type Standing struct {
	Instance string
	// Generation is that of the rules it decides with.
	Generation int64
	// Prepared is the last preparation it has loaded, or empty.
	Prepared string
}

// Preparation is a version that every instance has to load beside the rules in force.
type Preparation struct {
	ID     string
	Set    string
	Number int
}

// Plan is what the instances have to do.
type Plan struct {
	// Generation counts how often the rules of an area have changed.
	Generation int64
	// Preparation has no ID when nothing is being prepared.
	Preparation Preparation
}

// Proofs is what the evidence chain says about policy sets; provenance.History does.
type Proofs interface {
	// Compare asks for the versions in force and returns for every area that contradicts the chain what is
	// wrong there: lifecycle.ErrUnproven, or another error while nobody knows whether K03 has signed a version.
	// When it returns an error itself, nobody knows anything.
	Compare(
		ctx context.Context, inForce func(ctx context.Context) ([]lifecycle.Version, error),
	) (disputed map[wire.Area]error, err error)
	// Proven returns the versions in force in an area about which store and chain agree, and the sets about
	// which they do not.
	Proven(
		ctx context.Context, area wire.Area, stored lifecycle.Stored,
	) ([]lifecycle.Version, map[string]lifecycle.Dispute, error)
}

// Store is where the instances meet. Calls of several instances about the plan come one after the
// other, also with the step that changes the rules.
type Store interface {
	// Meet notes where an instance stands and returns the plan.
	Meet(ctx context.Context, standing Standing) (Plan, error)
	// Leave says that an instance is gone.
	Leave(ctx context.Context, instance string) error
	// Begin asks all instances to load a version. It returns lifecycle.ErrState while they are asked
	// for another one.
	Begin(ctx context.Context, wanted Preparation) error
	// Missing returns the instances that have not loaded it yet, and lifecycle.ErrInstances when the
	// preparation is over. Once an instance has met the others after its end, it never comes back.
	Missing(ctx context.Context, preparation string) ([]string, error)
	// End ends a preparation, if it lasts.
	End(ctx context.Context, preparation string) error
	// Behind reports whether an instance has not said yet that it decides by the rules in force.
	Behind(ctx context.Context) (bool, error)

	// InForce returns the versions in force in all areas with their content, and their generation. When
	// the rules are just changing, it waits for the end of that.
	InForce(ctx context.Context) ([]lifecycle.Version, int64, error)
	// Active returns those of one area.
	Active(ctx context.Context, area wire.Area) ([]lifecycle.Version, error)
	// Find returns a version with its content, or nil.
	Find(ctx context.Context, set string, number int) (*lifecycle.Version, error)
}
