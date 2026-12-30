package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
)

// memoryNewsStore 是 newsStore 的内存测试替身。
type memoryNewsStore struct {
	items    map[string][]models.NewsItem // key: source
	selected map[string]bool
}

func newMemoryNewsStore() *memoryNewsStore {
	return &memoryNewsStore{items: make(map[string][]models.NewsItem), selected: make(map[string]bool)}
}

func (m *memoryNewsStore) PendingSCSCovers(_ context.Context) ([]models.NewsItem, error) {
	var pending []models.NewsItem
	for _, item := range m.items["scs"] {
		if !m.selected[item.ID] {
			pending = append(pending, item)
		}
	}
	return pending, nil
}

func (m *memoryNewsStore) UpdateSCSCover(_ context.Context, id, image string) error {
	for i, item := range m.items["scs"] {
		if item.ID == id {
			m.items["scs"][i].Image = image
			m.selected[id] = true
		}
	}
	return nil
}

func (m *memoryNewsStore) SaveNewsArticle(_ context.Context, item models.NewsItem) error {
	m.selected[item.ID] = true
	list := m.items[item.Source]
	for i, existing := range list {
		if existing.ID == item.ID {
			list[i] = item
			return nil
		}
	}
	m.items[item.Source] = append(list, item)
	return nil
}

func (m *memoryNewsStore) NewsList(_ context.Context, source string, limit int) ([]models.NewsItem, error) {
	result := make([]models.NewsItem, 0)
	for _, list := range m.items {
		for _, item := range list {
			if source == "" || item.Source == source {
				result = append(result, item)
			}
		}
	}
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (m *memoryNewsStore) UpdateNewsArticleImages(_ context.Context, update repositories.NewsImageUpdate) error {
	for _, list := range m.items {
		for i := range list {
			if list[i].ID == update.ID {
				list[i].Image = update.Image
				list[i].Content = update.Content
				return nil
			}
		}
	}
	return nil
}

func (m *memoryNewsStore) NewsIDs(_ context.Context) (map[string]bool, error) {
	result := make(map[string]bool)
	for _, list := range m.items {
		for _, item := range list {
			result[item.ID] = true
		}
	}
	return result, nil
}

func TestParseRSSNews(t *testing.T) {
	data := []byte(`<rss version="2.0"><channel><item>
<title>Introducing Ray Anti-Cheat</title><link>https://truckersmp.com/blog/350</link>
<description><![CDATA[<p>Today, we are introducing Ray.</p><img src="https://static.truckersmp.com/cover.jpg">]]></description>
<enclosure url="https://static.truckersmp.com/cover.jpg"/><guid>350</guid>
<pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><category>News</category>
</item></channel></rss>`)
	entries, err := parseFeed(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d", len(entries))
	}
	item := buildNewsItem(config.NewsSourceConfig{Key: "truckersmp", Name: "TruckersMP"}, entries[0], "https://news.example.com")
	if item.Title != "Introducing Ray Anti-Cheat" || item.Image != "https://static.truckersmp.com/cover.jpg" {
		t.Fatalf("unexpected item: %+v", item)
	}
	if item.Description != "Today, we are introducing Ray." {
		t.Fatalf("description = %q", item.Description)
	}
	if !strings.HasPrefix(item.ArticleURL, "https://news.example.com/blog/introducing-ray-anti-cheat-") {
		t.Fatalf("article URL = %q", item.ArticleURL)
	}
	if item.PublishedAt.Format(time.RFC3339) != "2026-11-10T10:29:52Z" {
		t.Fatalf("publishedAt = %s", item.PublishedAt)
	}
}

func TestParseAtomNewsAndSanitizeHTML(t *testing.T) {
	data := []byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry>
<id>tag:blogger.com,1999:blog-1.post-2</id><published>2026-11-29T17:00:00+01:00</published>
<title>Think Before You MOD</title><link rel="alternate" href="https://blog.scssoft.com/2026/11/think-before-you-mod.html"/>
<author><name>Alex</name></author><content type="html"><![CDATA[
<div><a href="https://blogger.googleusercontent.com/full.jpg"><img src="https://blogger.googleusercontent.com/cover.jpg" onerror="alert(1)"></a>
<br>Dear community<script>alert(1)</script><a href="javascript:alert(1)">bad</a></div>]]></content>
</entry></feed>`)
	entries, err := parseFeed(data)
	if err != nil {
		t.Fatal(err)
	}
	item := buildNewsItem(config.NewsSourceConfig{Key: "scs", Name: "SCS Software"}, entries[0], "https://news.example.com")
	if item.Author != "Alex" || item.Image != "https://blogger.googleusercontent.com/full.jpg" {
		t.Fatalf("unexpected item: %+v", item)
	}
	for _, forbidden := range []string{"script", "javascript:", "onerror", "alert(1)"} {
		if strings.Contains(item.Content, forbidden) {
			t.Fatalf("content contains %q: %s", forbidden, item.Content)
		}
	}
	if !strings.Contains(item.Content, `rel="noopener noreferrer nofollow"`) || !strings.Contains(item.Description, "Dear community") {
		t.Fatalf("unexpected sanitized content: %s / %s", item.Content, item.Description)
	}
}

func TestSCSNewsCover(t *testing.T) {
	const thumbnail = "https://blogger.googleusercontent.com/s72-c/intro.jpg"
	const intro = `<a href="https://blogger.googleusercontent.com/s948/intro.jpg"><img data-original-width="948" data-original-height="159" src="https://blogger.googleusercontent.com/w640/intro.jpg"></a>`
	const wide = `<a href="https://blogger.googleusercontent.com/s1920/wide.jpg"><img data-original-width="1920" data-original-height="622" src="https://blogger.googleusercontent.com/w640/wide.jpg"></a>`
	const mapImage = `<a href="https://blogger.googleusercontent.com/s3429/map.jpg"><img data-original-width="3429" data-original-height="1775" src="https://blogger.googleusercontent.com/w640/map.jpg"></a>`
	const screen = `<a href="https://blogger.googleusercontent.com/s1920/screen.jpg"><span><img data-original-width="1920" data-original-height="1080" src="https://blogger.googleusercontent.com/w640/screen.jpg"></span></a>`
	for _, test := range []struct{ name, content, want string }{
		{"closest to 16:9", intro + mapImage + screen, "https://blogger.googleusercontent.com/s1920/screen.jpg"},
		{"wide banner fallback", wide, "https://blogger.googleusercontent.com/s1920/wide.jpg"},
		{"prefer original over earlier preview", `<img data-original-width="1920" data-original-height="1080" src="https://blogger.googleusercontent.com/w640/first.jpg">` + screen, "https://blogger.googleusercontent.com/s1920/screen.jpg"},
		{"original before preview fallback", `<img src="https://example.org/preview.jpg">` + wide, "https://blogger.googleusercontent.com/s1920/wide.jpg"},
		{"minimum width", intro + `<img data-original-width="1279" data-original-height="720" src="https://example.com/small.jpg"><img data-original-width="1280" data-original-height="720" src="https://example.com/hd.jpg">`, "https://example.com/hd.jpg"},
		{"ignore hidden images", `<template>` + screen + `</template>` + intro, "https://blogger.googleusercontent.com/s948/intro.jpg"},
		{"ignore linked pages", `<a href="https://example.org/post"><img src="https://example.org/photo.jpg"></a>`, "https://example.org/photo.jpg"},
		{"ignore unrelated image hosts", `<a href="https://blogger.googleusercontent.com.example.org/other.jpg"><img src="https://example.org/photo.jpg"></a>`, "https://example.org/photo.jpg"},
		{"thumbnail fallback", `<img src="javascript:alert(1)">`, thumbnail},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := buildNewsItem(config.NewsSourceConfig{Key: "scs"}, feedEntry{Image: thumbnail, Content: test.content}, "")
			if item.Image != test.want {
				t.Fatalf("image = %q, want %q", item.Image, test.want)
			}
		})
	}
	item := buildNewsItem(config.NewsSourceConfig{Key: "truckersmp"}, feedEntry{Image: thumbnail, Content: screen}, "")
	if item.Image != thumbnail {
		t.Fatalf("TruckersMP enclosure replaced by %q", item.Image)
	}
}

func TestSCSBodyRetainsEscapedNamesAndUnrelatedLinks(t *testing.T) {
	const full = "https://blogger.googleusercontent.com/img/b/asset/s1920/a%2Fb%20c.jpg?x=1&amp;y=2"
	const src = "https://blogger.googleusercontent.com/img/b/asset/s320/a%2Fb%20c.jpg"
	const link = `<a href="https://example.org/gallery.jpg"><img src="https://example.org/photo.jpg"></a>`
	const body = `<a href="` + full + `"><img src="` + src + `"></a>` + link
	items := []models.NewsItem{{Source: "scs", Content: body}, {Source: "truckersmp", Content: body}}
	s := NewNewsService(nil, nil, newMemoryNewsStore(), 0, config.NewsConfig{})
	s.mirrorImages(context.Background(), items)
	if !strings.Contains(items[0].Content, "/s960/a%2Fb%20c.jpg?x=1&amp;y=2") || !strings.Contains(items[0].Content, full) || !strings.Contains(items[0].Content, `src="https://example.org/photo.jpg"`) || items[1].Content != body {
		t.Fatalf("unexpected changes: %+v", items)
	}
}

func TestSCSCoverSync(t *testing.T) {
	const original = "https://blogger.googleusercontent.com/s1920/photo.jpg"
	const preview = "https://blogger.googleusercontent.com/w640-h360/photo.jpg"
	const upgraded = "https://blogger.googleusercontent.com/s960/photo.jpg"
	const archived = "https://blogger.googleusercontent.com/s1920/archive.jpg"
	const stored = `<a href="https://blogger.googleusercontent.com/s948/header.jpg"><img src="https://cdn.example.com/header.jpg"></a><a href="` + archived + `"><img src="https://cdn.example.com/inline.jpg"></a>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed" {
			t.Errorf("unexpected dispatch: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"feed":{"entry":[{"id":{"$t":"existing"},"title":{"$t":"SCS"},"link":[{"rel":"alternate","href":"https://blog.scssoft.com/post"}],"published":{"$t":"2026-12-01T12:00:00Z"},"media$thumbnail":{"url":"https://blogger.googleusercontent.com/s72-c/photo.jpg"},"content":{"$t":"<a href='` + original + `'><img data-original-width='1920' data-original-height='1080' src='` + preview + `'></a>"}}]}}`))
	}))
	defer server.Close()
	cfg := config.NewsConfig{Sources: []config.NewsSourceConfig{{Key: "scs", URL: server.URL + "/feed"}}}
	ctx := context.Background()
	store := newMemoryNewsStore()
	s := NewNewsService(external.New(time.Second, 0, 0, 1000), nil, store, 0, cfg)
	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := s.List(ctx, "scs", 10)
	if err != nil || len(items) != 1 || items[0].Image != original || !strings.Contains(items[0].Content, `src="`+upgraded+`"`) || !strings.Contains(items[0].Content, `loading="lazy"`) {
		t.Errorf("new article = %+v, err = %v", items, err)
	}

	store = newMemoryNewsStore()
	store.items["scs"] = []models.NewsItem{
		{ID: "scs:815841d13f46", Source: "scs", Image: "https://cdn.example.com/old.jpg", Content: "stored body"},
		{ID: "scs:archive", Source: "scs", Image: "https://cdn.example.com/old.jpg", Content: stored},
	}
	cfg.BlogBaseURL, cfg.GitHubToken = "https://news.example.com", "test-token"
	s = NewNewsService(external.New(time.Second, 0, 0, 1000), nil, store, 0, cfg)
	s.githubAPIBaseURL, s.imagePrefix = server.URL, "https://cdn.example.com/"
	var calls atomic.Int32
	s.images = newsImageStoreFunc(func(_ context.Context, src string) (string, error) {
		calls.Add(1)
		switch src {
		case original:
			return "https://cdn.example.com/photo.jpg", nil
		case archived:
			return "https://cdn.example.com/archive.jpg", nil
		case "https://blogger.googleusercontent.com/s960/archive.jpg":
			return "https://cdn.example.com/preview.jpg", nil
		case "https://blogger.googleusercontent.com/s948/header.jpg":
			return "https://cdn.example.com/header.jpg", nil
		default:
			t.Errorf("unexpected mirror: %q", src)
			return "", context.Canceled
		}
	})
	for range 2 {
		if err := s.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	items, err = s.List(ctx, "scs", 10)
	if err != nil || len(items) != 2 || items[0].Image != "https://cdn.example.com/photo.jpg" || items[0].Content != "stored body" || items[1].Image != "https://cdn.example.com/archive.jpg" || !strings.Contains(items[1].Content, `href="https://cdn.example.com/archive.jpg"`) || !strings.Contains(items[1].Content, `src="https://cdn.example.com/preview.jpg"`) || calls.Load() != 5 {
		t.Fatalf("backfill = %+v, mirror calls = %d, err = %v", items, calls.Load(), err)
	}
}

func TestSCSBackfillReusesMirroredPreview(t *testing.T) {
	const preview = "https://cdn.example.com/news/preview.jpg"
	const failed = "https://example.org/unavailable.jpg"
	store := newMemoryNewsStore()
	store.items["scs"] = []models.NewsItem{{ID: "old", Source: "scs", Image: "https://cdn.example.com/news/thumb.jpg", Content: `<img src="` + preview + `"><img src="` + failed + `">`}}
	s := NewNewsService(nil, nil, store, 0, config.NewsConfig{})
	s.imagePrefix = "https://cdn.example.com/news/"
	s.images = newsImageStoreFunc(func(_ context.Context, src string) (string, error) {
		if src != failed {
			t.Errorf("already mirrored: %s", src)
		}
		return "", context.DeadlineExceeded
	})
	ctx := context.Background()
	if err := s.backfillSCSCovers(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s.backfillMirroredImages(ctx)
	}
	if got := store.items["scs"][0].Image; got != preview {
		t.Fatalf("image = %q, want %q", got, preview)
	}
}

type failingCoverStore struct{ *memoryNewsStore }

func (s failingCoverStore) UpdateSCSCover(ctx context.Context, id, image string) error {
	if id == "failed" {
		return context.DeadlineExceeded
	}
	return s.memoryNewsStore.UpdateSCSCover(ctx, id, image)
}

func TestSCSBackfillReportsWriteFailureAndContinues(t *testing.T) {
	store := failingCoverStore{newMemoryNewsStore()}
	store.items["scs"] = []models.NewsItem{{ID: "failed"}, {ID: "ok"}}
	s := NewNewsService(nil, nil, store, 0, config.NewsConfig{})
	err := s.backfillSCSCovers(context.Background(), nil)
	if err == nil || !store.selected["ok"] || store.selected["failed"] {
		t.Fatalf("err = %v, completed = %v", err, store.selected)
	}
}

func TestSCSBackfillKeepsExistingCoverOnFailure(t *testing.T) {
	const old = "https://cdn.example.com/previous.jpg"
	const full = "https://blogger.googleusercontent.com/s1920/retry.jpg"
	store := newMemoryNewsStore()
	store.items["scs"] = []models.NewsItem{{ID: "old", Source: "scs", Image: old, Content: `<a href="` + full + `"><img src="https://cdn.example.com/preview.jpg"></a>`}}
	s := NewNewsService(nil, nil, store, 0, config.NewsConfig{})
	s.images = newsImageStoreFunc(func(context.Context, string) (string, error) { return "", context.DeadlineExceeded })
	ctx := context.Background()
	if err := s.backfillSCSCovers(ctx, nil); err != nil {
		t.Fatal(err)
	}
	pending, err := store.PendingSCSCovers(ctx)
	if err != nil || len(pending) != 1 || pending[0].Image != old {
		t.Fatalf("after failed mirror: %+v, err = %v", pending, err)
	}
	s.images = nil
	if err := s.backfillSCSCovers(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := store.items["scs"][0].Image; got != full {
		t.Fatalf("without R2 got %q, want %q", got, full)
	}
}

type newsMemoryCache map[string][]byte

func (c newsMemoryCache) GetJSON(_ context.Context, key string, target any) (bool, error) {
	data, ok := c[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(data, target)
}

func (c newsMemoryCache) SetJSON(_ context.Context, key string, value any, _ time.Duration) error {
	data, err := json.Marshal(value)
	c[key] = data
	return err
}

func TestNewsServiceSyncWritesStoreAndListReadsIt(t *testing.T) {
	feedCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed" {
			http.NotFound(w, r)
			return
		}
		feedCalls++
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<rss><channel><item><title>TruckersMP News</title><link>https://truckersmp.com/blog/350</link><guid>350</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><description><![CDATA[<p>RSS summary</p><img src="https://static.truckersmp.com/cover.jpg">]]></description></item></channel></rss>`))
	}))
	defer server.Close()
	store := newMemoryNewsStore()
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, store, 0, config.NewsConfig{
		BlogBaseURL: "https://news.example.com",
		Sources:     []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL + "/feed"}},
	})
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Content != `<p>RSS summary</p><img src="https://static.truckersmp.com/cover.jpg">` || items[0].Description != "RSS summary" || items[0].Image != "https://static.truckersmp.com/cover.jpg" {
		t.Fatalf("unexpected items: %+v", items)
	}
	// List 不再访问源站：重复调用不应增加 feed 请求数。
	if _, err := service.List(context.Background(), "truckersmp", 10); err != nil {
		t.Fatal(err)
	}
	if feedCalls != 1 {
		t.Fatalf("feed calls = %d, want 1 (List must not hit upsource)", feedCalls)
	}
}

func TestNewsServiceSyncSkipsBlogDispatchWithoutBaseURL(t *testing.T) {
	dispatchCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			_, _ = w.Write([]byte(`<rss><channel><item><title>SCS News</title><link>https://blog.scssoft.com/news</link><guid>news</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate></item></channel></rss>`))
		case "/repos/owner/blog/dispatches":
			dispatchCalls++
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := newMemoryNewsStore()
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, store, 0, config.NewsConfig{
		GitHubRepository: "owner/blog", GitHubToken: "test-token",
		Sources: []config.NewsSourceConfig{{Key: "scs", Name: "SCS Software", URL: server.URL + "/feed"}},
	})
	service.githubAPIBaseURL = server.URL
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(context.Background(), "scs", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ArticleURL != "" || items[0].ShareURL != "" {
		t.Fatalf("blog integration is enabled without a base URL: %+v", items)
	}
	if dispatchCalls != 0 {
		t.Fatalf("dispatch calls = %d, want 0", dispatchCalls)
	}
}

func TestNewsServiceDispatchesOnlyNewItemsAndRetries(t *testing.T) {
	feedCalls := 0
	dispatchCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			feedCalls++
			newEntry := ""
			if feedCalls > 1 {
				newEntry = `<item><title>New SCS News</title><link>https://blog.scssoft.com/new</link><guid>new</guid><pubDate>Tue, 01 Dec 2026 16:00:00 +0000</pubDate></item>`
			}
			_, _ = w.Write([]byte(`<rss><channel>` + newEntry + `<item><title>Old SCS News</title><link>https://blog.scssoft.com/old</link><guid>old</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate></item></channel></rss>`))
		case "/repos/owner/blog/dispatches":
			dispatchCalls++
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("unexpected dispatch method or authorization: %s", r.Method)
			}
			var body struct {
				EventType     string `json:"event_type"`
				ClientPayload struct {
					Source string   `json:"source"`
					IDs    []string `json:"ids"`
				} `json:"client_payload"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode dispatch: %v", err)
			}
			if body.EventType != "official-news-updated" || body.ClientPayload.Source != "scs" || len(body.ClientPayload.IDs) != 1 || !strings.HasPrefix(body.ClientPayload.IDs[0], "scs:") {
				t.Errorf("unexpected dispatch body: %+v", body)
			}
			if dispatchCalls == 2 {
				http.Error(w, `{"message":"temporary failure"}`, http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := newMemoryNewsStore()
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, store, 0, config.NewsConfig{
		BlogBaseURL: "https://news.example.com", CacheTTL: config.Duration{Duration: time.Hour},
		GitHubRepository: "owner/blog", GitHubToken: "test-token",
		Sources: []config.NewsSourceConfig{{Key: "scs", Name: "SCS Software", URL: server.URL + "/feed"}},
	})
	service.githubAPIBaseURL = server.URL

	// 第一次同步：仅旧文章，dispatch 一次。
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatchCalls != 1 {
		t.Fatalf("initial dispatch calls = %d, want 1", dispatchCalls)
	}
	// 第二次出现新文章：dispatch 携带新 ID。
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatchCalls != 2 {
		t.Fatalf("second dispatch calls = %d, want 2", dispatchCalls)
	}
	// 第三次无新文章：不再 dispatch。
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatchCalls != 2 {
		t.Fatalf("third dispatch calls = %d, want 2 (no new items)", dispatchCalls)
	}
}

func TestSanitizeHTMLConvertsYouTubeEmbedToSafeLink(t *testing.T) {
	content := sanitizeHTML(`<div><iframe src="https://www.youtube-nocookie.com/embed/aqz-KE-bpKQ"></iframe></div><p><iframe src="https://store.steampowered.com/widget/3793190/"></iframe></p><iframe src="https://example.com/embed"></iframe>`)
	if content != `<div><a href="https://www.youtube.com/watch?v=aqz-KE-bpKQ"></a></div><p><a href="https://store.steampowered.com/app/3793190/"></a></p>` {
		t.Fatalf("content = %q", content)
	}
}

func TestSanitizeHTMLKeepsSafeArticleMarkup(t *testing.T) {
	content := sanitizeHTML(`<h2>Title</h2><ul><li><strong>One</strong></li></ul><iframe src="https://example.com"></iframe><p>Text</p>`)
	if strings.Contains(content, "iframe") || !strings.Contains(content, "<h2>Title</h2>") || !strings.Contains(content, "<strong>One</strong>") {
		t.Fatalf("content = %q", content)
	}
}
