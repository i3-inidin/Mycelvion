// The contracts of K09, and reading its deletion log.

package knowledge

import (
	"context"
	_ "embed"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
)

// Subjects of K09 that say what is gone.
const (
	Originals   = "mycelvion.k09.originals"
	Derivatives = "mycelvion.k09.derivatives"
)

// page is how many deletions K12 asks for at once.
const page = 1000

var (
	//go:embed generated/k09.events.v1.json
	eventsText []byte
	//go:embed generated/k09.retrieval.v1.json
	retrievalText []byte
)

var (
	// Events is the contract k09.events.v1, whose events the unit follows.
	Events = contract.MustLoad(eventsText)
	// Retrieval is the contract k09.retrieval.v1, which has the deletion log.
	Retrieval = contract.MustLoad(retrievalText)
)

// Provider describes K09 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k09", Address: address, Contract: Retrieval}
}

// part is a part of the deletion log. The watermark is the number of the last deletion in the log.
type part struct {
	Deletions []struct {
		Object wire.ID `json:"object"`
		// Statements became invalid with the object, because they name it as a source.
		Statements []wire.ID `json:"statements"`
		Sequence   int64     `json:"sequence"`
	} `json:"deletions"`
	Watermark int64 `json:"watermark"`
}

// gone returns the originals and statements that are gone, each with the cause.
func (p part) gone() map[wire.ID]string {
	causes := make(map[wire.ID]string, len(p.Deletions))
	for _, each := range p.Deletions {
		causes[each.Object] = deletions.Original
		for _, statement := range each.Statements {
			causes[statement] = deletions.Statement
		}
	}
	return causes
}

// end returns the number of the last deletion in the part.
func (p part) end() int64 { return p.Deletions[len(p.Deletions)-1].Sequence }

// read returns the deletions after a number, in their order.
func (f *Follower) read(ctx context.Context, after int64) (read part, err error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	_, err = f.Calls.Call(ctx, "listDeletions", client.Input{Query: url.Values{
		"after": {strconv.FormatInt(after, 10)}, "limit": {strconv.Itoa(page)},
	}}, &read)
	return read, err
}
