package external

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

type AIClient struct {
	http    *Client
	baseURL string
	apiKey  string
	model   string
	prompt  string
}

func NewAIClient(httpClient *Client, baseURL, apiKey, model, prompt string) *AIClient {
	return &AIClient{http: httpClient, baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, model: model, prompt: prompt}
}

func (c *AIClient) Enabled() bool { return c.apiKey != "" && c.model != "" }

func (c *AIClient) Translate(ctx context.Context, text string) (string, error) {
	if !c.Enabled() {
		return "", fmt.Errorf("AI translation is not configured")
	}
	body := map[string]any{
		"model":       c.model,
		"temperature": 0.2,
		"messages":    []map[string]string{{"role": "system", "content": c.prompt}, {"role": "user", "content": text}},
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	headers := map[string]string{"Authorization": "Bearer " + c.apiKey}
	if err := c.http.DoJSON(ctx, http.MethodPost, c.baseURL+"/chat/completions", headers, body, &result); err != nil {
		return "", err
	}
	if result.Error != nil {
		return "", fmt.Errorf("AI translation: %s", result.Error.Message)
	}
	if len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("AI translation returned no result")
	}
	return strings.TrimSpace(result.Choices[0].Message.Content), nil
}
