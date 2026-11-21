package external

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

type SteamClient struct {
	baseURL string
	http    *Client
}

type SteamApp struct {
	SteamAppID       int    `json:"steam_appid"`
	Type             string `json:"type"`
	Name             string `json:"name"`
	IsFree           bool   `json:"is_free"`
	ShortDescription string `json:"short_description"`
	HeaderImage      string `json:"header_image"`
	Background       string `json:"background"`
	PriceOverview    *struct {
		Initial         int `json:"initial"`
		Final           int `json:"final"`
		DiscountPercent int `json:"discount_percent"`
	} `json:"price_overview"`
	DLC []int `json:"dlc"`
}

func NewSteamClient(baseURL string, httpClient *Client) *SteamClient {
	return &SteamClient{baseURL: baseURL, http: httpClient}
}

func (c *SteamClient) AppDetails(ctx context.Context, appID int) (SteamApp, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return SteamApp{}, err
	}
	query := u.Query()
	query.Set("cc", "CN")
	query.Set("appids", strconv.Itoa(appID))
	u.RawQuery = query.Encode()
	var result map[string]struct {
		Success bool     `json:"success"`
		Data    SteamApp `json:"data"`
	}
	if err := c.http.GetJSON(ctx, u.String(), map[string]string{"Accept-Language": "zh-CN,zh;q=0.9"}, &result); err != nil {
		return SteamApp{}, err
	}
	entry, ok := result[strconv.Itoa(appID)]
	if !ok || !entry.Success {
		return SteamApp{}, fmt.Errorf("Steam app %d is unavailable", appID)
	}
	return entry.Data, nil
}
