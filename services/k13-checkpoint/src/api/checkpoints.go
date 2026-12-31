// The operations. What they answer about checkpoints comes from the register as it is, so it is the same
// for every instance; the state is that of this one.

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// Parts are what the answers come from.
type Parts struct {
	Signer      *checkpoints.Signer
	Checkpoints checkpoints.Register
	Stamper     *stamps.Stamper
	Stamps      stamps.Register
}

// API answers the operations of the unit.
type API struct{ Parts }

// New returns the answers of a unit.
func New(from Parts) *API {
	return &API{from}
}

// Provided returns the contract with its operations.
func (a *API) Provided() server.Provided {
	return server.Provided{Contract: Checkpoints, Handlers: server.Handlers{
		"latestCheckpoint": a.latestCheckpoint, "getCheckpoint": a.getCheckpoint, "health": a.health,
	}}
}

// latestCheckpoint returns the checkpoint that was signed last, of all or of those that the request asks about.
func (a *API) latestCheckpoint(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.complete(); err != nil {
		return nil, err
	}
	epoch, err := asked(request, "epoch")
	if err != nil {
		return nil, err
	}
	within, err := asked(request, "within")
	if err != nil {
		return nil, err
	}
	found, err := a.Checkpoints.Last(ctx, checkpoints.Which{
		Epoch: epoch, Within: within, Stamped: request.Query.Get("stamped") == "true",
	})
	return a.shown(ctx, found, err)
}

// complete refuses to answer as long as the register does not have what was kept outside of the
// installation. Whoever compares something with the last checkpoint must not get an older one.
func (a *API) complete() error {
	if err := a.Signer.Complete(); err != nil {
		return Catalogue.New("halted.provider", problem.WithCause(err))
	}
	return nil
}

// getCheckpoint returns the checkpoint of a tree size.
func (a *API) getCheckpoint(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.complete(); err != nil {
		return nil, err
	}
	size, err := number("size", request.Path["size"])
	if err != nil {
		return nil, err
	}
	epoch, err := asked(request, "epoch")
	if err != nil {
		return nil, err
	}
	found, err := a.Checkpoints.Find(ctx, epoch, size)
	return a.shown(ctx, found, err)
}

// asked returns a number from the query, or zero if the request does not have it.
func asked(request *server.Request, name string) (uint64, error) {
	if text := request.Query.Get(name); text != "" {
		return number(name, text)
	}
	return 0, nil
}

// number reads a whole number. It matches the contract; what cannot be read is beyond every range.
func number(name, text string) (uint64, error) {
	value, err := strconv.ParseUint(text, 10, 63)
	if err != nil {
		return 0, Catalogue.New("invalid.request", problem.WithDetail(name), problem.WithCause(err))
	}
	return value, nil
}

// shown answers with a checkpoint (Checkpoint in the contract) and its time stamp. One without a time stamp
// names the next checkpoint that has one, if there is such a checkpoint.
func (a *API) shown(ctx context.Context, found checkpoints.Signed, err error) (*server.Answer, error) {
	if errors.Is(err, checkpoints.ErrNotFound) {
		return nil, Catalogue.New("invalid.not_found", problem.WithCause(err))
	}
	if err != nil {
		return nil, err
	}
	shown := struct {
		Note      string         `json:"note"`
		Epoch     uint64         `json:"epoch"`
		Size      uint64         `json:"size"`
		Root      wire.Hash      `json:"root"`
		Created   wire.Timestamp `json:"created"`
		Token     []byte         `json:"timestamp_token,omitzero"`
		Provider  string         `json:"timestamp_provider,omitzero"`
		Witnessed uint64         `json:"witnessed_by,omitzero"`
	}{Note: string(found.Note), Epoch: found.Epoch, Size: found.Size, Root: found.Root, Created: found.Created}
	stamp, err := a.Stamps.Covering(ctx, found.Tree)
	switch {
	case errors.Is(err, stamps.ErrNotFound):
	case err != nil:
		return nil, err
	case stamp.Size == found.Size:
		shown.Token, shown.Provider = stamp.Token, stamp.Provider
	default:
		shown.Witnessed = stamp.Size
	}
	return server.JSON(http.StatusOK, shown), nil
}

// health says how the signing goes. What this instance does not know is absent.
func (a *API) health(context.Context, *server.Request) (*server.Answer, error) {
	state, last := a.Signer.Report()
	stamp, gap := a.Stamper.Report()
	var since wire.Timestamp
	if gap != nil {
		since = gap.From
	}
	return server.JSON(http.StatusOK, struct {
		Signing      checkpoints.State `json:"signing"`
		Last         wire.Timestamp    `json:"last_checkpoint,omitzero"`
		Epoch        uint64            `json:"epoch,omitzero"`
		Size         uint64            `json:"size,omitzero"`
		Stamped      wire.Timestamp    `json:"last_timestamp,omitzero"`
		StampedEpoch uint64            `json:"last_timestamp_epoch,omitzero"`
		StampedSize  uint64            `json:"last_timestamp_size,omitzero"`
		Gap          wire.Timestamp    `json:"timestamp_gap_since,omitzero"`
	}{state, last.Created, last.Epoch, last.Size, stamp.Time, stamp.Epoch, stamp.Size, since}), nil
}
