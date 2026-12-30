package external

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimitExceedsBatchDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := New(time.Second, 0, 0, 1)
	if _, err := client.GetBytes(context.Background(), server.URL, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := client.GetBytes(ctx, server.URL, nil); !errors.Is(err, ErrRateLimitWait) {
		t.Fatalf("expected local rate limit, got %v", err)
	}
}
