package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTruckyTraffic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/traffic" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("game") != "ets2" || r.URL.Query().Get("server") != "sim1" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"response":[{"country":"Germany","locations":[]}]}`))
	}))
	defer server.Close()

	client := NewTruckyClient(server.URL, New(time.Second, 0, 0, 1000))
	result, err := client.Traffic(context.Background(), "ets2", "sim1")
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != `[{"country":"Germany","locations":[]}]` {
		t.Fatalf("unexpected response: %s", result)
	}
}
