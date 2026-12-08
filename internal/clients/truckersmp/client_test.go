package truckersmp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
)

func TestBans(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/bans/5468604" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"error":false,"response":[{"active":true,"reason":"§2.1 - Hacking","timeAdded":"2026-01-02 03:04:05","expiration":null,"adminName":"Admin","adminID":123}]}`))
	}))
	defer server.Close()

	client := New(server.URL, external.New(time.Second, 0, 0, 1000))
	bans, err := client.Bans(context.Background(), 5468604)
	if err != nil {
		t.Fatal(err)
	}
	if len(bans) != 1 || !bans[0].Active || bans[0].AdminID != 123 || bans[0].TimeAdded == nil {
		t.Fatalf("unexpected bans: %+v", bans)
	}
}

func TestPlayerBySteamID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/player/76561198403791369" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"error":false,"response":{"id":5468604,"name":"Spawn_92","steamID":"76561198403791369"}}`))
	}))
	defer server.Close()

	client := New(server.URL, external.New(time.Second, 0, 0, 1000))
	player, err := client.PlayerBySteamID(context.Background(), "76561198403791369")
	if err != nil {
		t.Fatal(err)
	}
	if player.ID != 5468604 || player.Name != "Spawn_92" {
		t.Fatalf("unexpected player: %+v", player)
	}
}
