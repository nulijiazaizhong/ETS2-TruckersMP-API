package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func clearProxyEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		t.Setenv(key, "")
	}
}

func TestChatCompletionsAssemblesSSEAndInjectsOptions(t *testing.T) {
	clearProxyEnvironment(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization was forwarded: %q", got)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["stream"] != true {
			t.Errorf("stream = %v, want true", payload["stream"])
		}
		if payload["temperature"] != 0.2 {
			t.Errorf("temperature = %v, want 0.2", payload["temperature"])
		}
		kwargs := payload["chat_template_kwargs"].(map[string]any)
		if kwargs["enable_thinking"] != false {
			t.Errorf("enable_thinking = %v, want false", kwargs["enable_thinking"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"id":"chatcmpl-test","model":"Index-Translate-35B-A3B","choices":[{"delta":{"content":"危险"}}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"驾驶"}}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, "data: [DONE]")
	}))
	defer upstream.Close()

	handler := newProxyHandler(upstream.URL, defaultModel, "")
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"Index-Translate-35B-A3B","temperature":0.2,"messages":[{"role":"user","content":"Dangerous driving"}]}`))
	request.Header.Set("Authorization", "Bearer index")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("CORS header = %q", got)
	}
	var result struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ID != "chatcmpl-test" || result.Model != defaultModel || len(result.Choices) != 1 || result.Choices[0].Message.Content != "危险驾驶" {
		t.Fatalf("unexpected response: %s", response.Body.String())
	}
}

func TestChatCompletionsPassesStreamThrough(t *testing.T) {
	clearProxyEnvironment(t)
	const body = `data: {"choices":[{"delta":{"content":"你好"}}]}

data: [DONE]

`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(body))
	}))
	defer upstream.Close()

	handler := newProxyHandler(upstream.URL, defaultModel, "")
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"stream":true,"messages":[]}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK || response.Body.String() != body {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestResponsesNormalizesInputAndForwardsStatus(t *testing.T) {
	clearProxyEnvironment(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		messages := payload["messages"].([]any)
		message := messages[0].(map[string]any)
		if message["content"] != "Dangerous driving" || message["role"] != "user" {
			t.Errorf("message = %v", message)
		}
		if payload["temperature"] != float64(0) {
			t.Errorf("temperature = %v", payload["temperature"])
		}
		kwargs := payload["chat_template_kwargs"].(map[string]any)
		if kwargs["enable_thinking"] != false {
			t.Errorf("enable_thinking = %v", kwargs["enable_thinking"])
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"output":"ok"}`))
	}))
	defer upstream.Close()

	handler := newProxyHandler(upstream.URL, defaultModel, "")
	request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"input":"Dangerous driving"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusCreated || strings.TrimSpace(response.Body.String()) != `{"output":"ok"}` {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestHealthModelsAndBadRequests(t *testing.T) {
	clearProxyEnvironment(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer upstream.Close()
	handler := newProxyHandler(upstream.URL, defaultModel, "")

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK || response.Body.String() != "Index-Translate Proxy Ready\n" {
		t.Fatalf("health response: %d %q", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	var models struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &models); err != nil || len(models.Data) != 3 {
		t.Fatalf("models response: %s", response.Body.String())
	}

	for _, test := range []struct {
		path string
		body string
	}{
		{path: "/v1/chat/completions", body: "{"},
		{path: "/v1/responses", body: "{}"},
	} {
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("POST %s status = %d, body = %s", test.path, response.Code, response.Body.String())
		}
	}
	if calls.Load() != 0 {
		t.Errorf("upstream was called %d times for bad requests", calls.Load())
	}
}

func TestRetryableUpstreamFailure(t *testing.T) {
	clearProxyEnvironment(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusInternalServerError)
			return
		}
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"危险驾驶"}}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, "data: [DONE]")
	}))
	defer upstream.Close()

	handler := newProxyHandler(upstream.URL, defaultModel, "")
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"messages":[]}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "危险驾驶") {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls = %d, want 2", calls.Load())
	}
}
