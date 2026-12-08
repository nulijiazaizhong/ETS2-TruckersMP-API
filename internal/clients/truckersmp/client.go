package truckersmp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
)

var ErrPlayerNotFound = errors.New("TruckersMP player not found")
var ErrVTCNotFound = errors.New("TruckersMP VTC not found")

type Client struct {
	baseURL string
	http    *external.Client
}

func New(baseURL string, httpClient *external.Client) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpClient}
}

func (c *Client) Player(ctx context.Context, id int) (Player, error) {
	return c.player(ctx, strconv.Itoa(id))
}

func (c *Client) PlayerBySteamID(ctx context.Context, steamID string) (Player, error) {
	return c.player(ctx, steamID)
}

func (c *Client) player(ctx context.Context, id string) (Player, error) {
	var result envelope[Player]
	err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/player/%s", c.baseURL, id), nil, &result)
	if isStatus(err, http.StatusNotFound) || strings.Contains(errorText(err), "Unable to find player") {
		return Player{}, ErrPlayerNotFound
	}
	if err != nil {
		return Player{}, err
	}
	if bool(result.Error) {
		return Player{}, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) Bans(ctx context.Context, id int) ([]Ban, error) {
	var result envelope[[]Ban]
	if err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/bans/%d", c.baseURL, id), nil, &result); err != nil {
		return nil, err
	}
	if bool(result.Error) {
		return nil, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) VTCMember(ctx context.Context, vtcID, memberID int) (VTCMember, error) {
	var result envelope[VTCMember]
	if err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/vtc/%d/member/%d", c.baseURL, vtcID, memberID), nil, &result); err != nil {
		return VTCMember{}, err
	}
	if bool(result.Error) {
		return VTCMember{}, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) Servers(ctx context.Context) ([]Server, error) {
	var result envelope[[]Server]
	if err := c.http.GetJSON(ctx, c.baseURL+"/v2/servers", nil, &result); err != nil {
		return nil, err
	}
	if bool(result.Error) {
		return nil, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) VTC(ctx context.Context, id int) (VTC, error) {
	var result envelope[VTC]
	err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/vtc/%d", c.baseURL, id), nil, &result)
	if isStatus(err, http.StatusNotFound) || strings.Contains(errorText(err), "Page not found") {
		return VTC{}, ErrVTCNotFound
	}
	if err != nil {
		return VTC{}, err
	}
	if bool(result.Error) {
		return VTC{}, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) VTCMembers(ctx context.Context, id int) (VTCMembers, error) {
	var result envelope[VTCMembers]
	if err := c.http.GetJSON(ctx, fmt.Sprintf("%s/v2/vtc/%d/members", c.baseURL, id), nil, &result); err != nil {
		return VTCMembers{}, err
	}
	if bool(result.Error) {
		return VTCMembers{}, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.Response, nil
}

func (c *Client) GameTime(ctx context.Context) (int64, error) {
	var result GameTime
	if err := c.http.GetJSON(ctx, c.baseURL+"/v2/game_time", nil, &result); err != nil {
		return 0, err
	}
	if bool(result.Error) {
		return 0, &UpstreamError{Descriptor: result.Descriptor}
	}
	return result.GameTime, nil
}

func (c *Client) Version(ctx context.Context) (Version, error) {
	var result Version
	err := c.http.GetJSON(ctx, c.baseURL+"/v2/version", nil, &result)
	return result, err
}

func isStatus(err error, status int) bool {
	var statusErr *external.StatusError
	return errors.As(err, &statusErr) && statusErr.StatusCode == status
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
