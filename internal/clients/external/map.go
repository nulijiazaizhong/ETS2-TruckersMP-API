package external

import (
	"context"
	"fmt"
)

type MapClient struct {
	url  string
	http *Client
}

type MapPlayer struct {
	MpID     int     `json:"MpId"`
	Name     string  `json:"Name"`
	PlayerID int     `json:"PlayerId"`
	ServerID int     `json:"ServerId"`
	X        int     `json:"X"`
	Y        int     `json:"Y"`
	Heading  float64 `json:"Heading"`
	Time     int64   `json:"Time"`
}

func NewMapClient(url string, httpClient *Client) *MapClient {
	return &MapClient{url: url, http: httpClient}
}

func (c *MapClient) FullMap(ctx context.Context) ([]MapPlayer, error) {
	var result struct {
		Status bool        `json:"Status"`
		Data   []MapPlayer `json:"Data"`
	}
	if err := c.http.GetJSON(ctx, c.url, nil, &result); err != nil {
		return nil, err
	}
	if !result.Status {
		return nil, fmt.Errorf("map upstream returned an unsuccessful status")
	}
	return result.Data, nil
}
