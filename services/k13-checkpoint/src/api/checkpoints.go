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
)

// API answers the operations of the unit.
type API struct {
	signer   *checkpoints.Signer
	register checkpoints.Register
}

// New returns the answers of a unit with this signer and its register.
func New(signer *checkpoints.Signer, register checkpoints.Register) *API {
	return &API{signer, register}
}

// Provided returns the contract with its operations.
func (a *API) Provided() server.Provided {
	return server.Provided{Contract: Checkpoints, Handlers: server.Handlers{
		"latestCheckpoint": a.latestCheckpoint, "getCheckpoint": a.getCheckpoint, "health": a.health,
	}}
}

// latestCheckpoint returns the checkpoint that was signed last.
func (a *API) latestCheckpoint(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	return shown(a.register.Latest(ctx))
}

// getCheckpoint returns the checkpoint of a tree size.
func (a *API) getCheckpoint(ctx context.Context, request *server.Request) (*server.Answer, error) {
	size, err := number("size", request.Path["size"])
	if err != nil {
		return nil, err
	}
	var epoch uint64
	if text := request.Query.Get("epoch"); text != "" {
		if epoch, err = number("epoch", text); err != nil {
			return nil, err
		}
	}
	return shown(a.register.Find(ctx, epoch, size))
}

// number reads a whole number. It matches the contract; what cannot be read is beyond every range.
func number(name, text string) (uint64, error) {
	value, err := strconv.ParseUint(text, 10, 63)
	if err != nil {
		return 0, Catalogue.New("invalid.request", problem.WithDetail(name), problem.WithCause(err))
	}
	return value, nil
}

// shown answers with a checkpoint (Checkpoint in the contract).
func shown(found checkpoints.Signed, err error) (*server.Answer, error) {
	if errors.Is(err, checkpoints.ErrNotFound) {
		return nil, Catalogue.New("invalid.not_found", problem.WithCause(err))
	}
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, struct {
		Note    string         `json:"note"`
		Epoch   uint64         `json:"epoch"`
		Size    uint64         `json:"size"`
		Root    wire.Hash      `json:"root"`
		Created wire.Timestamp `json:"created"`
	}{string(found.Note), found.Epoch, found.Size, found.Root, found.Created}), nil
}

// health says how the signing goes. What this instance does not know is absent.
func (a *API) health(context.Context, *server.Request) (*server.Answer, error) {
	state, last := a.signer.Report()
	return server.JSON(http.StatusOK, struct {
		Signing checkpoints.State `json:"signing"`
		Last    wire.Timestamp    `json:"last_checkpoint,omitzero"`
		Epoch   uint64            `json:"epoch,omitzero"`
		Size    uint64            `json:"size,omitzero"`
	}{state, last.Created, last.Epoch, last.Size}), nil
}
