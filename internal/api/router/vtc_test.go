package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/truckersmp"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/redis/go-redis/v9"
)

type vtcCacheHook struct{ sync.Map }

func (*vtcCacheHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (*vtcCacheHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *vtcCacheHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		switch cmd.Name() {
		case "get":
			value, ok := h.Load(cmd.Args()[1])
			if !ok {
				cmd.SetErr(redis.Nil)
				return redis.Nil
			}
			cmd.(*redis.StringCmd).SetVal(value.(string))
		case "set":
			h.Store(cmd.Args()[1], string(cmd.Args()[2].([]byte)))
		default:
			return next(ctx, cmd)
		}
		return nil
	}
}

func TestVTCQueries(t *testing.T) {
	responses := map[string]string{
		"/v2/vtc":                     `{"recent":[{"id":42,"verified":true,"dlcs":[]}],"featured":[],"featured_cover":[]}`,
		"/v2/vtc/42/news":             `{"news":[]}`,
		"/v2/vtc/42/news/1":           `{"id":1,"content":"body","published_at":"2026-01-01 12:00:00"}`,
		"/v2/vtc/42/roles":            `{"roles":[{"id":2}]}`,
		"/v2/vtc/42/role/2":           `{"id":2,"owner":true}`,
		"/v2/vtc/42/members":          `{"members":[{"id":3,"user_id":99,"steam_id":76561199015706337}]}`,
		"/v2/vtc/42/member/3":         `{"id":3,"user_id":99,"roles":[{"id":2}]}`,
		"/v2/vtc/42/events":           `[{"id":4,"dlcs":[]}]`,
		"/v2/vtc/42/events/4":         `{"id":4,"attendances":{"confirmed_users":[{"id":99}]}}`,
		"/v2/vtc/42/events/attending": `[{"id":5}]`,
		"/v2/vtc/42/partners":         `[{"partners":[{"id":6,"sender":{"id":42},"receiver":{"id":7}}],"pending_requests_count":8}]`,
	}
	var mu sync.Mutex
	calls := map[string]int{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		body, ok := responses[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"error":false,"response":` + body + `}`))
	}))
	defer upstream.Close()
	hook := &vtcCacheHook{}
	hook.Store("tmpapi:vtc:42:profile", `{"vtcId":42,"ownerTmpId":99,"tag":"abc"}`)
	rdb := redis.NewClient(&redis.Options{})
	defer rdb.Close()
	rdb.AddHook(hook)
	tmp := truckersmp.New(upstream.URL, external.New(2*time.Second, 0, 0, 1000))
	router := New(Dependencies{VTC: services.NewVTCService(nil, cache.New(rdb), tmp, time.Hour, time.Minute, time.Minute)})
	get := func(path string, code int) json.RawMessage {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/vtc/"+path, nil))
		var result struct {
			Code int
			Data json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Code != code || w.Code != map[int]int{200: 200, 400: 400, 10002: 200}[code] {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return result.Data
	}
	const info = "info?vtcId=42"
	for _, path := range []string{"info", "memberAll?vtcId=0", info + "&include=other", info + "&memberId=-2", info + "&newsId=", info + "&roleId=x", info + "&eventId=0"} {
		get(path, 400)
	}
	base := get(info, 200)
	if len(calls) != 0 {
		t.Fatalf("unexpected upstream calls: %v", calls)
	}
	var index struct{ Recent []struct{ VTCID, Level int } }
	if err := json.Unmarshal(get("list", 200), &index); err != nil || len(index.Recent) != 1 || index.Recent[0].VTCID != 42 || index.Recent[0].Level != 3 {
		t.Fatalf("index: %+v %v", index, err)
	}
	var selected map[string]json.RawMessage
	if err := json.Unmarshal(get(info+"&include=news,news&roleId=2", 200), &selected); err != nil || string(selected["news"]) != "[]" || selected["role"] == nil || selected["roles"] != nil || selected["partners"] != nil {
		t.Fatalf("selected: %s %v", selected, err)
	}
	all := get(info+"&include=all&newsId=1&roleId=2&memberId=3&eventId=4", 200)
	var data struct {
		Article struct{ Content string }
		Members []struct {
			SteamID string
			IsOwner bool
		}
		Member struct {
			MemberID int
			IsOwner  bool
		}
		Events, Attending    []struct{ ID int }
		Event                struct{ ID int }
		PendingRequestsCount int
	}
	if err := json.Unmarshal(all, &data); err != nil {
		t.Fatal(err)
	}
	if data.Article.Content != "body" || data.PendingRequestsCount != 8 {
		t.Errorf("unexpected news or partnership data: %s", all)
	}
	if len(data.Members) != 1 || data.Members[0].SteamID != "76561199015706337" || !data.Members[0].IsOwner {
		t.Errorf("unexpected members: %+v", data.Members)
	}
	if !data.Member.IsOwner || data.Member.MemberID != 3 {
		t.Errorf("unexpected member: %+v", data.Member)
	}
	if len(data.Events) != 1 || data.Events[0].ID != 4 || len(data.Attending) != 1 || data.Attending[0].ID != 5 || data.Event.ID != 4 {
		t.Errorf("unexpected events: hosted=%v attending=%v event=%v", data.Events, data.Attending, data.Event)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(all, &fields); err != nil || string(fields["members"]) != string(get("memberAll?vtcId=42", 200)) || string(get(info, 200)) != string(base) {
		t.Fatal("legacy response mismatch")
	}
	mu.Lock()
	for path := range responses {
		if calls[path] != 1 {
			t.Errorf("%s called %d times", path, calls[path])
		}
	}
	mu.Unlock()
	if string(get(info+"&newsId=999", 10002)) != "null" {
		t.Error("expected null on missing article")
	}
}
