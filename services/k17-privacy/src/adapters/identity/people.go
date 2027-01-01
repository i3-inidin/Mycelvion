// Package identity asks K02 whether people can be named in an area (contract k02.identity.v1).
package identity

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// timeout bounds one question to K02.
	timeout = 2 * time.Second
	// parallel is how many questions of one request are under way at a time.
	parallel = 8
)

// Provider describes K02 for the client that asks for facts.
func Provider(address string) client.Provider {
	provider := tokens.Provider(address)
	provider.Timeout = timeout
	return provider
}

// Losses knows what the database lacks since a restore; postgres.Losses does.
type Losses interface {
	// Compared returns an error as long as nobody knows what the database lacks.
	Compared(ctx context.Context) error
	// Lacks reports whether that can be something of one of the kinds about a person whom K02 has erased.
	Lacks(ctx context.Context, area wire.Area, person wire.Pseudonym, kinds []string) (bool, error)
}

// People asks K02 about people.
type People struct {
	calls     *client.Client
	losses    Losses
	catalogue *problem.Catalogue
}

// NewPeople returns the people that K02 knows. The client is one for Provider.
func NewPeople(calls *client.Client, losses Losses, catalogue *problem.Catalogue) *People {
	return &People{calls, losses, catalogue}
}

// named are the people whom somebody names in an area, and the kinds of losses that this can make up for.
type named struct {
	area    wire.Area
	lost    []string
	persons []wire.Pseudonym
}

// facts is what K02 says about somebody.
type facts struct {
	Principal wire.Pseudonym `json:"principal"`
	Kind      string         `json:"kind"`
	State     string         `json:"state"`
	Areas     []wire.Area    `json:"areas"`
}

// belongs says whether data protection of an area can name somebody. K02 takes the areas from people who
// leave the organisation, so those can be named everywhere until they are erased.
func (f facts) belongs(area wire.Area) bool {
	if f.Kind != "person" || f.State == "erased" {
		return false
	}
	return slices.Contains(f.Areas, area) || f.State == "deprovisioned" && len(f.Areas) == 0
}

// isErased says whether K02 has erased a person and kept only their pseudonym.
func (f facts) isErased() bool { return f.Kind == "person" && f.State == "erased" }

// Check returns k17.invalid.person unless all of them are people of the area that K02 has not erased. Somebody whom it
// has erased can be named all the same if the database of K17 lacks something of the kinds in lost since a restore: it
// can have been about them. The error names the place in the list and not the person, because errors are logged, and
// it is the same for somebody who is erased and somebody whom nobody knows. So is the error before the first comparison
// after a start: with something in lost it comes before K02 is asked about anybody.
func (p *People) Check(ctx context.Context, area wire.Area, lost []string, persons ...wire.Pseudonym) error {
	if len(lost) > 0 {
		if err := p.losses.Compared(ctx); err != nil {
			return err
		}
	}
	asked := named{area, lost, persons}
	ctx, cancel := callctx.OnOwnAccount(ctx)
	defer cancel()
	var asking sync.WaitGroup
	var once sync.Once
	var failure error
	places := make(chan int)
	for range min(parallel, len(persons)) {
		asking.Go(func() {
			for place := range places {
				if err := p.check(ctx, asked, place); err != nil {
					once.Do(func() { failure = err })
					cancel()
				}
			}
		})
	}
	for place := range persons {
		places <- place
	}
	close(places)
	asking.Wait()
	return failure
}

// check asks K02 about one person of the list.
func (p *People) check(ctx context.Context, asked named, place int) error {
	person := asked.persons[place]
	var found facts
	path := map[string]string{"principal": string(person)}
	_, err := p.calls.Call(ctx, "getFacts", client.Input{Path: path}, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return p.refuse(place)
	}
	if err != nil {
		return err
	}
	if found.Principal != person {
		return p.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("k02 answered about somebody else than person %d", place+1)))
	}
	if found.belongs(asked.area) {
		return nil
	}
	if found.isErased() && len(asked.lost) > 0 {
		if lacks, err := p.losses.Lacks(ctx, asked.area, person, asked.lost); lacks || err != nil {
			return err
		}
	}
	return p.refuse(place)
}

// refuse says which of the people cannot be named.
func (p *People) refuse(place int) error {
	return p.catalogue.New("invalid.person",
		problem.WithDetail(fmt.Sprintf("person %d is not known in this area", place+1)))
}
