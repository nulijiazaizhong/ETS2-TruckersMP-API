package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type upstreamClient struct {
	apiBase       string
	proxyOverride string
	mu            sync.Mutex
	cacheKey      string
	clients       []*http.Client
}

func newUpstreamClient(apiBase, proxyOverride string) *upstreamClient {
	return &upstreamClient{apiBase: strings.TrimRight(apiBase, "/"), proxyOverride: proxyOverride}
}

func (u *upstreamClient) fetch(payload map[string]any, path string, timeout time.Duration) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var lastErr error
	backoff := []time.Duration{300 * time.Millisecond, 600 * time.Millisecond, 1200 * time.Millisecond}
	for attempt := 0; attempt < 4; attempt++ {
		response, err := u.openWithFallback(body, path, timeout)
		if err == nil && response.StatusCode >= 200 && response.StatusCode < 300 {
			return response, nil
		}
		if err == nil && !retryableStatus(response.StatusCode) {
			return response, nil
		}
		if response != nil {
			response.Body.Close()
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("upstream returned %s", response.Status)
		}
		if attempt < 3 {
			debugLog(fmt.Sprintf("upstream attempt %d failed (%v); retry in %s", attempt+1, lastErr, backoff[attempt]))
			time.Sleep(backoff[attempt])
		}
	}
	return nil, lastErr
}

func (u *upstreamClient) openWithFallback(body []byte, path string, timeout time.Duration) (*http.Response, error) {
	clients := u.getClients(timeout)
	var lastResponse *http.Response
	var lastErr error
	for index, client := range clients {
		req, err := http.NewRequest(http.MethodPost, u.apiBase+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Index-Translate-Proxy/1.0")
		response, err := client.Do(req)
		if err == nil && response.StatusCode >= 200 && response.StatusCode < 300 {
			if lastResponse != nil {
				lastResponse.Body.Close()
			}
			return response, nil
		}
		if err != nil {
			lastErr = err
			debugLog(fmt.Sprintf("opener %d failed (%v); next", index, err))
			continue
		}
		if lastResponse != nil {
			lastResponse.Body.Close()
		}
		lastResponse = response
		debugLog(fmt.Sprintf("opener %d non-2xx %d; next", index, response.StatusCode))
	}
	if lastResponse != nil {
		return lastResponse, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no opener available")
	}
	return nil, lastErr
}

func (u *upstreamClient) getClients(timeout time.Duration) []*http.Client {
	proxy := u.detectedProxy()
	key := fmt.Sprintf("%s|%s", proxy, timeout)
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.clients != nil && u.cacheKey == key {
		return u.clients
	}
	u.clients = buildClients(proxy, timeout)
	u.cacheKey = key
	if proxy != "" {
		debugLog(fmt.Sprintf("system/override proxy available (fallback): %s", proxy))
	}
	return u.clients
}

func (u *upstreamClient) detectedProxy() string {
	if u.proxyOverride != "" {
		return u.proxyOverride
	}
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func buildClients(proxy string, timeout time.Duration) []*http.Client {
	directTimeout := 5 * time.Second
	if timeout < directTimeout {
		directTimeout = timeout
	}
	directTransport := &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			dialer := &net.Dialer{Timeout: directTimeout, KeepAlive: 30 * time.Second}
			return dialer.DialContext(ctx, "tcp4", address)
		},
		TLSHandshakeTimeout:   directTimeout,
		ResponseHeaderTimeout: directTimeout,
	}
	clients := []*http.Client{{Transport: directTransport}}
	if proxy != "" {
		if proxyURL, err := url.Parse(proxy); err == nil {
			proxyTransport := &http.Transport{
				Proxy: http.ProxyURL(proxyURL),
				DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
					return dialer.DialContext(ctx, network, address)
				},
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: timeout,
			}
			clients = append(clients, &http.Client{Transport: proxyTransport})
		} else {
			debugLog(fmt.Sprintf("proxy handler build failed: %v", err))
		}
	}
	return clients
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

type proxyHandler struct {
	defaultModel string
	upstream     *upstreamClient
}

func newProxyHandler(apiBase, defaultModel, upstreamProxy string) *proxyHandler {
	return &proxyHandler{defaultModel: defaultModel, upstream: newUpstreamClient(apiBase, upstreamProxy)}
}

func (h *proxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet:
		h.serveGET(w, r)
	case http.MethodPost:
		h.servePOST(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "*")
}

func (h *proxyHandler) serveGET(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch path {
	case "/v1/models", "/models":
		models := make([]map[string]any, 0, len(availableModels))
		for _, model := range availableModels {
			models = append(models, map[string]any{"id": model, "object": "model", "created": 0, "owned_by": "bilibili"})
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": models})
	case "/", healthPath, "/v1" + healthPath:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "Index-Translate Proxy Ready\n")
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func (h *proxyHandler) servePOST(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	var upstreamPath string
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		upstreamPath = "/chat/completions"
	case strings.HasSuffix(path, "/responses"):
		upstreamPath = "/responses"
	case strings.HasSuffix(path, "/completions"):
		upstreamPath = "/completions"
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		debugLog(fmt.Sprintf("PARSE FAIL path=%s err=%v", path, err))
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad request: " + err.Error()})
		return
	}
	preparePayload(payload, h.defaultModel)
	if upstreamPath == "/chat/completions" {
		h.proxyChatCompletions(w, payload, upstreamPath)
		return
	}
	if err := normalizeMessages(payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	preparePayload(payload, h.defaultModel)
	debugLog(fmt.Sprintf("IN path=%s model=%v msgs=%s", path, payload["model"], debugMessages(payload["messages"])))
	h.forward(w, payload, upstreamPath)
}

func preparePayload(payload map[string]any, defaultModel string) {
	if model, ok := payload["model"].(string); !ok || model == "" {
		payload["model"] = defaultModel
	}
	kwargs, ok := payload["chat_template_kwargs"].(map[string]any)
	if !ok {
		kwargs = map[string]any{}
		payload["chat_template_kwargs"] = kwargs
	}
	kwargs["enable_thinking"] = false
	if payload["temperature"] == nil {
		payload["temperature"] = float64(0)
	}
}

func normalizeMessages(payload map[string]any) error {
	if _, exists := payload["messages"]; !exists {
		switch input := payload["input"].(type) {
		case string:
			payload["messages"] = []map[string]string{{"role": "user", "content": input}}
		case []any:
			texts := make([]string, 0, len(input))
			for _, item := range input {
				if object, ok := item.(map[string]any); ok {
					content, _ := object["content"].(string)
					if content == "" {
						content, _ = object["text"].(string)
					}
					texts = append(texts, content)
				} else {
					texts = append(texts, fmt.Sprint(item))
				}
			}
			nonempty := texts[:0]
			for _, text := range texts {
				if text != "" {
					nonempty = append(nonempty, text)
				}
			}
			payload["messages"] = []map[string]string{{"role": "user", "content": strings.Join(nonempty, "\n")}}
		}
	}
	if messages, ok := payload["messages"]; !ok || !truthy(messages) {
		return fmt.Errorf("no messages/input provided")
	}
	return nil
}

func (h *proxyHandler) proxyChatCompletions(w http.ResponseWriter, payload map[string]any, upstreamPath string) {
	clientWantsStream := truthy(payload["stream"])
	payload["stream"] = true
	debugLog(fmt.Sprintf("IN chat model=%v stream->upstream msgs=%s", payload["model"], debugMessages(payload["messages"])))
	response, err := h.upstream.fetch(payload, upstreamPath, 120*time.Second)
	if err != nil {
		debugLog(fmt.Sprintf("UPSTREAM FAIL err=%v", err))
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer response.Body.Close()
	w.Header().Set("Connection", "close")
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		copyUpstreamResponse(w, response)
		return
	}
	if clientWantsStream {
		w.Header().Set("Content-Type", contentType(response, "text/event-stream"))
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(response.StatusCode)
		copyAndFlush(w, response.Body)
		return
	}
	assembleChatResponse(w, response.Body, payload["model"].(string))
}

func (h *proxyHandler) forward(w http.ResponseWriter, payload map[string]any, upstreamPath string) {
	response, err := h.upstream.fetch(payload, upstreamPath, 120*time.Second)
	if err != nil {
		debugLog(fmt.Sprintf("UPSTREAM FAIL err=%v", err))
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer response.Body.Close()
	w.Header().Set("Connection", "close")
	copyUpstreamResponse(w, response)
}

func copyUpstreamResponse(w http.ResponseWriter, response *http.Response) {
	for _, header := range []string{"Content-Type", "Cache-Control", "Content-Encoding", "Retry-After"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	copyAndFlush(w, response.Body)
}

func copyAndFlush(w http.ResponseWriter, body io.Reader) {
	flusher, _ := w.(http.Flusher)
	buffer := make([]byte, 32*1024)
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func assembleChatResponse(w http.ResponseWriter, body io.Reader, requestedModel string) {
	parts := strings.Builder{}
	meta := map[string]string{}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			continue
		}
		var event struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			continue
		}
		if event.ID != "" && meta["id"] == "" {
			meta["id"] = event.ID
		}
		if event.Model != "" && meta["model"] == "" {
			meta["model"] = event.Model
		}
		if len(event.Choices) > 0 {
			parts.WriteString(event.Choices[0].Delta.Content)
		}
	}
	model := meta["model"]
	if model == "" {
		model = requestedModel
	}
	id := meta["id"]
	if id == "" {
		id = "chatcmpl-proxy"
	}
	result := map[string]any{
		"id": id, "object": "chat.completion", "created": time.Now().Unix(), "model": model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]string{"role": "assistant", "content": parts.String()},
			"finish_reason": "stop",
		}},
		"usage": nil,
	}
	w.Header().Set("Connection", "close")
	writeJSON(w, http.StatusOK, result)
}

func contentType(response *http.Response, fallback string) string {
	if value := response.Header.Get("Content-Type"); value != "" {
		return value
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

func debugMessages(value any) string {
	data, _ := json.Marshal(value)
	runes := []rune(string(data))
	if len(runes) > 300 {
		runes = runes[:300]
	}
	return string(runes)
}

var debugLogMutex sync.Mutex

func debugLog(message string) {
	debugLogMutex.Lock()
	defer debugLogMutex.Unlock()
	executable, err := os.Executable()
	if err != nil {
		return
	}
	path := filepath.Join(filepath.Dir(executable), "proxy_requests.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 1_000_000 {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintf(file, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), message)
}
