// The pilot mode of an area (K17 LLD 5).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/pilot"
)

// managePilot is the action of K03 to switch the pilot mode.
const managePilot = "pilot.manage"

// Pilots keeps the pilot mode of the areas; postgres.Pilots does.
type Pilots interface {
	Pilot(ctx context.Context, area wire.Area) (pilot.Pilot, error)
	Set(ctx context.Context, area wire.Area, wanted pilot.Setting) (pilot.Pilot, error)
}

// pilotMode answers the operations about the pilot mode.
type pilotMode struct {
	pilots Pilots
	rights Rights
}

// PilotMode returns the operations about the pilot mode.
func PilotMode(pilots Pilots, rights Rights) server.Handlers {
	p := pilotMode{pilots, rights}
	return server.Handlers{"getPilot": p.get, "setPilot": p.set}
}

// get returns the pilot mode of the area of the caller.
func (p pilotMode) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := personally(request); err != nil {
		return nil, err
	}
	found, err := p.pilots.Pilot(ctx, request.Call.Token.Area)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}

// set sets or ends the pilot mode of the area of the caller.
func (p pilotMode) set(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted pilot.Setting
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	if err := personally(request); err != nil {
		return nil, err
	}
	if err := require(ctx, p.rights, request, managePilot); err != nil {
		return nil, err
	}
	wanted, err := wanted.Check()
	if err != nil {
		return nil, refusal(err)
	}
	found, err := p.pilots.Set(ctx, request.Call.Token.Area, wanted)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}
