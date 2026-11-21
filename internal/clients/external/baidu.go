package external

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
)

type BaiduClient struct {
	http  *Client
	appID string
	key   string
}

func NewBaiduClient(httpClient *Client, appID, key string) *BaiduClient {
	return &BaiduClient{http: httpClient, appID: appID, key: key}
}

func (c *BaiduClient) Enabled() bool { return c.appID != "" && c.key != "" }

func (c *BaiduClient) Translate(ctx context.Context, text string) (string, error) {
	if !c.Enabled() {
		return "", fmt.Errorf("Baidu translation is not configured")
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	salt := hex.EncodeToString(random[:])
	signature := md5.Sum([]byte(c.appID + text + salt + c.key))
	query := url.Values{
		"from": {"auto"}, "to": {"zh"}, "appid": {c.appID}, "salt": {salt},
		"sign": {hex.EncodeToString(signature[:])}, "q": {text},
	}
	var result struct {
		ErrorCode   string `json:"error_code"`
		ErrorMsg    string `json:"error_msg"`
		TransResult []struct {
			Dst string `json:"dst"`
		} `json:"trans_result"`
	}
	if err := c.http.GetJSON(ctx, "https://fanyi-api.baidu.com/api/trans/vip/translate?"+query.Encode(), nil, &result); err != nil {
		return "", err
	}
	if result.ErrorCode != "" {
		return "", fmt.Errorf("Baidu translation %s: %s", result.ErrorCode, result.ErrorMsg)
	}
	if len(result.TransResult) == 0 {
		return "", fmt.Errorf("Baidu translation returned no result")
	}
	return result.TransResult[0].Dst, nil
}
