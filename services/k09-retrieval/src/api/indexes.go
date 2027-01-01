// The operations for the indexes of an area (K09 LLD 3.1). K03 decides about each of them.

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// getIndexes returns how the indexes of the area are.
func (a *administrator) getIndexes(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	if err := a.require(ctx, area, "area/"+string(area)); err != nil {
		return nil, err
	}
	found, err := a.service.Indexes(ctx, area)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}

// repeatWork orders work again that was given up.
func (a *administrator) repeatWork(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var which knowledge.WorkSelection
	if err := request.Decode(&which); err != nil {
		return nil, err
	}
	area := request.Call.Token.Area
	if err := a.require(ctx, area, "area/"+string(area)); err != nil {
		return nil, err
	}
	return a.entries.Once(ctx, request, func(ctx context.Context) (*server.Answer, error) {
		count, err := a.service.RepeatWork(ctx, area, which)
		return server.JSON(http.StatusOK, map[string]int{"repeated": count}), err
	})
}
