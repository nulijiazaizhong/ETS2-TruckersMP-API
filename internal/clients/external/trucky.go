package external

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type TruckyClient struct {
	baseURL string
	http    *Client
}

func NewTruckyClient(baseURL string, httpClient *Client) *TruckyClient {
	return &TruckyClient{baseURL: baseURL, http: httpClient}
}

func (c *TruckyClient) Online(ctx context.Context, playerID int) (json.RawMessage, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v3/map/online"
	query := u.Query()
	query.Set("playerID", strconv.Itoa(playerID))
	u.RawQuery = query.Encode()
	var result struct {
		Response json.RawMessage `json:"response"`
	}
	if err := c.http.GetJSON(ctx, u.String(), nil, &result); err != nil {
		return nil, err
	}
	if len(result.Response) == 0 {
		return nil, fmt.Errorf("Trucky online response is missing response")
	}
	return result.Response, nil
}

func (c *TruckyClient) Traffic(ctx context.Context, game, server string) (json.RawMessage, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v2/traffic"
	query := u.Query()
	query.Set("game", game)
	query.Set("server", server)
	u.RawQuery = query.Encode()
	var result struct {
		Response json.RawMessage `json:"response"`
	}
	if err := c.http.GetJSON(ctx, u.String(), nil, &result); err != nil {
		return nil, err
	}
	if len(result.Response) == 0 {
		return nil, fmt.Errorf("Trucky traffic response is missing response")
	}
	return result.Response, nil
}
