package external

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

var ErrRateLimitWait = errors.New("local rate limit wait failed")

type Client struct {
	http     *http.Client
	retries  int
	backoff  time.Duration
	requests int
	limiters sync.Map
}

func New(timeout time.Duration, retries int, backoff time.Duration, requestsPerMinute int) *Client {
	return &Client{
		http: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment, MaxIdleConns: 100, MaxIdleConnsPerHost: 10,
				IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second,
			},
		},
		retries: retries, backoff: backoff, requests: requestsPerMinute,
	}
}

type StatusError struct {
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("upstream returned HTTP %d: %s", e.StatusCode, e.Body)
}

func (c *Client) GetJSON(ctx context.Context, rawURL string, headers map[string]string, target any) error {
	return c.DoJSON(ctx, http.MethodGet, rawURL, headers, nil, target)
}

func (c *Client) DoJSON(ctx context.Context, method, rawURL string, headers map[string]string, body, target any) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	var payload []byte
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	data, err := c.do(ctx, method, rawURL, headers, payload, "application/json")
	if err != nil {
		return err
	}
	if target == nil {
		return nil
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode %s response: %w", parsed.Host, err)
	}
	return nil
}

func (c *Client) GetBytes(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	return c.do(ctx, http.MethodGet, rawURL, headers, nil, "application/rss+xml, application/atom+xml, application/xml, text/xml, */*")
}

func (c *Client) do(ctx context.Context, method, rawURL string, headers map[string]string, payload []byte, accept string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	limiter := c.limiter(parsed.Host)
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if err := limiter.Wait(ctx); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: %w", ErrRateLimitWait, err)
		}
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.backoff * time.Duration(1<<(attempt-1))):
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", "TMP-API-Go/2.0")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return data, nil
		}

		lastErr = &StatusError{StatusCode: resp.StatusCode, Body: string(data)[:min(len(data), 512)]}
		if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
			return nil, lastErr
		}
		if retryAfter := parseRetryAfter(resp.Header.Get("Retry-After")); retryAfter > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryAfter):
			}
		}
	}
	return nil, fmt.Errorf("upstream request failed after %d attempts: %w", c.retries+1, lastErr)
}

func (c *Client) limiter(host string) *rate.Limiter {
	if value, ok := c.limiters.Load(host); ok {
		return value.(*rate.Limiter)
	}
	limiter := rate.NewLimiter(rate.Limit(float64(c.requests)/60), c.requests)
	actual, _ := c.limiters.LoadOrStore(host, limiter)
	return actual.(*rate.Limiter)
}

func parseRetryAfter(value string) time.Duration {
	seconds, err := strconv.Atoi(value)
	if err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return 0
}
